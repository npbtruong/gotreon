package service

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/google/uuid"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// MediaService stores uploads and hands out signed URLs. Whoever renders a page
// decides if the viewer may see a file; the file endpoint only checks the signature.
type MediaService struct {
	Deps
	platform *PlatformService

	// Decoding pictures needs much memory and ffmpeg all the processor it can get, so
	// only a few run at the same time however many people upload.
	decoding, encodings chan struct{}

	received atomic.Int64 // bytes that visitors of a demo have uploaded
}

func newMedia(d Deps, platform *PlatformService) *MediaService {
	places := 2
	if d.Config.Demo { // runs on the smallest servers
		places = 1
	}
	return &MediaService{Deps: d, platform: platform, decoding: make(chan struct{}, places), encodings: make(chan struct{}, places)}
}

const (
	signedMediaTTL = 6 * time.Hour
	maxSide        = 8000       // of a picture, in pixels
	maxPixels      = 24_000_000 // decoding takes four bytes for each
	personalQuota  = 1 << 30    // files that belong to a person and not to a page

	demoPixels  = 13_000_000 // a photo of a phone
	demoStorage = 100 << 20  // of all visitors together
)

// slot waits for a free place; the returned function gives it back.
func slot(ctx context.Context, places chan struct{}) (func(), error) {
	select {
	case places <- struct{}{}:
		return func() { <-places }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// room checks the storage quota before a file is kept.
func (s *MediaService) room(ctx context.Context, in UploadInput) error {
	used, quota, err := int64(0), int64(personalQuota), error(nil)
	if in.CreatorID != nil {
		quota = int64(s.platform.Int(ctx, "storage_gb")) << 30
		used, err = s.Store.StorageUsed(ctx, *in.CreatorID)
	} else {
		used, err = s.Store.PersonalStorage(ctx, in.UserID)
	}
	if err == nil && used+in.Header.Size > quota {
		err = domain.InvalidField("file", "Đã hết dung lượng lưu trữ. Hãy xoá bớt tệp cũ rồi thử lại.")
	}
	return err
}

// URL returns the address of a file; private files get an expiring signature.
func (s *MediaService) URL(m *domain.Media) string {
	if m == nil {
		return ""
	}
	if m.IsPublic {
		return "/media/" + m.ID
	}
	return "/media/" + m.ID + "?sig=" + s.Keys.Sign("media:"+m.ID, signedMediaTTL)
}

// Verify checks the signature of a private file.
func (s *MediaService) Verify(id, sig string) bool { return s.Keys.Verify("media:"+id, sig) }

func (s *MediaService) Get(ctx context.Context, id string) (*domain.Media, error) {
	return s.Store.Media.Get(ctx, id)
}

type UploadInput struct {
	UserID    int64
	CreatorID *int64
	Header    *multipart.FileHeader
	Public    bool
	ImageOnly bool
	MaxWidth  int  // >0 re-encodes the image, which also strips EXIF/GPS data
	Sample    bool // comes with the sample data and not from a visitor
}

// strict applies the rules of a public demo. Strangers use it to host files under our
// name, so it takes pictures only, from people the staff has confirmed, and draws
// every picture again: whatever was hidden in the file is gone.
func (s *MediaService) strict(ctx context.Context, in *UploadInput) error {
	u, err := s.Store.Users.Get(ctx, in.UserID)
	if err != nil {
		return err
	}
	if !u.IsVerified() {
		return domain.InvalidField("file", "Bản demo chỉ nhận ảnh từ tài khoản đã được xác minh")
	}
	if s.received.Load()+in.Header.Size > demoStorage {
		return domain.InvalidField("file", "Bản demo đã nhận đủ ảnh, hãy thử lại vào hôm sau")
	}
	in.ImageOnly, in.MaxWidth = true, cmp.Or(in.MaxWidth, 1600)
	return nil
}

// Upload detects the real type of a file and stores it.
func (s *MediaService) Upload(ctx context.Context, in UploadInput) (*domain.Media, error) {
	if in.Header == nil || in.Header.Size == 0 {
		return nil, domain.InvalidField("file", "Hãy chọn một tệp")
	}
	strict := s.Config.Demo && !in.Sample
	if strict {
		if err := s.strict(ctx, &in); err != nil {
			return nil, err
		}
	}
	limit := s.Config.MaxUploadMB << 20
	if in.ImageOnly {
		limit = min(limit, 15<<20)
	}
	if in.Header.Size > limit {
		return nil, domain.InvalidField("file", fmt.Sprintf("Tệp vượt quá %d MB", limit>>20))
	}
	if err := s.room(ctx, in); err != nil {
		return nil, err
	}
	f, err := in.Header.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	mt, err := mimetype.DetectReader(f)
	if err != nil {
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	mime, _, _ := strings.Cut(mt.String(), ";")
	m := &domain.Media{ID: uuid.NewString(), CreatedAt: domain.Now(), UserID: in.UserID, CreatorID: in.CreatorID, Name: filepath.Base(in.Header.Filename), Mime: mime, Kind: mediaKind(mime), IsPublic: in.Public}
	if strict && m.Kind != "image" {
		return nil, domain.InvalidField("file", "Bản demo chỉ nhận ảnh JPG, PNG, GIF hoặc WebP")
	}
	if in.ImageOnly && m.Kind != "image" {
		return nil, domain.InvalidField("file", "Chỉ chấp nhận ảnh JPG, PNG, GIF hoặc WebP")
	}
	ext := mt.Extension()
	var body io.Reader = f
	if m.Kind == "image" {
		cfg, _, err := image.DecodeConfig(f)
		if err != nil || cfg.Width > maxSide || cfg.Height > maxSide || cfg.Width*cfg.Height > maxPixels {
			return nil, domain.InvalidField("file", "Ảnh bị lỗi hoặc có kích thước quá lớn (tối đa 24 triệu điểm ảnh, mỗi cạnh 8000)")
		}
		if strict && cfg.Width*cfg.Height > demoPixels {
			return nil, domain.InvalidField("file", "Bản demo chỉ nhận ảnh tối đa 13 triệu điểm ảnh")
		}
		m.Width, m.Height = cfg.Width, cfg.Height
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if photo := mime == "image/jpeg" || mime == "image/webp"; in.MaxWidth > 0 && (photo || strict) {
			release, err := slot(ctx, s.decoding)
			if err != nil {
				return nil, err
			}
			defer release()
			img, _, err := image.Decode(f)
			if err != nil {
				return nil, domain.InvalidField("file", "Không đọc được ảnh")
			}
			img = fit(img, in.MaxWidth)
			var buf bytes.Buffer
			if photo {
				m.Mime, ext, err = "image/jpeg", ".jpg", jpeg.Encode(&buf, img, &jpeg.Options{Quality: 86})
			} else { // keeps transparency; of an animation the first picture remains
				m.Mime, ext, err = "image/png", ".png", png.Encode(&buf, img)
			}
			if err != nil {
				return nil, err
			}
			body = &buf
			m.Width, m.Height = img.Bounds().Dx(), img.Bounds().Dy()
		}
	}
	m.Path = domain.Now().Format("2006/01/") + m.ID + ext
	if m.Size, err = s.Files.Save(m.Path, body); err != nil {
		return nil, err
	}
	if m.Kind == "video" || m.Kind == "audio" {
		s.probe(ctx, m)
	}
	if err := s.Store.Media.Create(ctx, m); err != nil {
		_ = s.Files.Delete(m.Path)
		return nil, err
	}
	if strict {
		s.received.Add(m.Size)
	}
	return m, nil
}

func mediaKind(mime string) string {
	switch {
	case mime == "image/jpeg", mime == "image/png", mime == "image/gif", mime == "image/webp":
		return "image"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	}
	return "file"
}

func fit(src image.Image, maxWidth int) image.Image {
	b := src.Bounds()
	if b.Dx() <= maxWidth {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, maxWidth, max(1, b.Dy()*maxWidth/b.Dx())))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}

// HasFFmpeg reports whether clips and posters can be generated on this machine.
func (s *MediaService) HasFFmpeg() bool { _, err := exec.LookPath("ffmpeg"); return err == nil }

// probe fills duration and poster; both are optional niceties.
func (s *MediaService) probe(ctx context.Context, m *domain.Media) {
	src := s.Files.LocalPath(m.Path)
	if src == "" || !s.HasFFmpeg() {
		return
	}
	release, err := slot(ctx, s.encodings)
	if err != nil {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "json", src).Output()
	var info struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err == nil && json.Unmarshal(out, &info) == nil {
		d, _ := strconv.ParseFloat(info.Format.Duration, 64)
		m.Duration = int(d + 0.5)
	}
	if m.Kind == "video" {
		poster := strings.TrimSuffix(m.Path, filepath.Ext(m.Path)) + "_poster.jpg"
		at := strconv.Itoa(min(2, m.Duration/2))
		if exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-y", "-ss", at, "-i", src, "-frames:v", "1", "-vf", "scale='min(1280,iw)':-2", s.Files.LocalPath(poster)).Run() == nil {
			m.PosterPath = poster
		}
	}
}

// Clip cuts a short excerpt out of a video into a new public file.
func (s *MediaService) Clip(ctx context.Context, src *domain.Media, start, length int) (*domain.Media, error) {
	if src.Kind != "video" {
		return nil, domain.Invalid("Chỉ có thể cắt clip từ video")
	}
	if length < 3 || length > 90 || start < 0 || (src.Duration > 0 && start+length > src.Duration+1) {
		return nil, domain.InvalidField("start", "Clip dài 3–90 giây và phải nằm trong video")
	}
	in := s.Files.LocalPath(src.Path)
	if in == "" || !s.HasFFmpeg() {
		return nil, domain.Invalid("Máy chủ chưa cài ffmpeg nên chưa thể cắt clip")
	}
	m := &domain.Media{ID: uuid.NewString(), CreatedAt: domain.Now(), UserID: src.UserID, CreatorID: src.CreatorID, Kind: "video", Name: "clip-" + src.Name, Mime: "video/mp4", IsPublic: true}
	m.Path = domain.Now().Format("2006/01/") + m.ID + ".mp4"
	out := s.Files.LocalPath(m.Path)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return nil, err
	}
	if err := s.cut(ctx, in, out, start, length); err != nil {
		return nil, err
	}
	if st, err := os.Stat(out); err == nil {
		m.Size = st.Size()
	}
	s.probe(ctx, m)
	return m, s.Store.Media.Create(ctx, m)
}

func (s *MediaService) cut(ctx context.Context, in, out string, start, length int) error {
	release, err := slot(ctx, s.encodings)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-y", "-ss", strconv.Itoa(start), "-i", in, "-t", strconv.Itoa(length),
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "24", "-vf", "scale='min(1280,iw)':-2", "-pix_fmt", "yuv420p", "-c:a", "aac", "-movflags", "+faststart", out)
	if msg, err := cmd.CombinedOutput(); err != nil {
		s.Log.Error("ffmpeg clip", "err", err, "output", string(msg))
		return domain.Invalid("Không cắt được clip từ video này")
	}
	return nil
}

// Open returns the content of a file, or of its poster.
func (s *MediaService) Open(m *domain.Media, poster bool) (io.ReadSeekCloser, string, error) {
	path, mime := m.Path, m.Mime
	if poster {
		if m.PosterPath == "" {
			return nil, "", domain.ErrNotFound
		}
		path, mime = m.PosterPath, "image/jpeg"
	}
	f, err := s.Files.Open(path)
	if err != nil {
		return nil, "", domain.ErrNotFound
	}
	return f, mime, nil
}

// Captions stores a WebVTT subtitle track for a video.
func (s *MediaService) Captions(ctx context.Context, creatorID int64, id string, h *multipart.FileHeader) error {
	m, err := s.Store.Media.First(ctx, repository.Where("id = ? AND creator_id = ? AND kind = ?", id, creatorID, "video"))
	if err != nil {
		return err
	}
	if h == nil || h.Size > 2<<20 {
		return domain.InvalidField("captions", "Tệp phụ đề không hợp lệ (tối đa 2 MB)")
	}
	f, err := h.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), []byte("WEBVTT")) {
		return domain.InvalidField("captions", "Phụ đề phải ở định dạng WebVTT (.vtt)")
	}
	path := strings.TrimSuffix(m.Path, filepath.Ext(m.Path)) + ".vtt"
	if _, err := s.Files.Save(path, bytes.NewReader(raw)); err != nil {
		return err
	}
	_, err = s.Store.Media.Update(ctx, map[string]any{"captions_path": path}, repository.Where("id = ?", id))
	return err
}

// Library lists the uploads of a page.
func (s *MediaService) Library(ctx context.Context, creatorID int64, kind, q string, page int) (domain.Page[domain.Media], error) {
	return s.Store.Media.Page(ctx, page, 24, []repository.Scope{repository.Where("creator_id = ?", creatorID),
		repository.If(kind != "", repository.Where("kind = ?", kind)), repository.If(q != "", repository.Like(q, "name", "alt"))}, repository.Order("created_at DESC"))
}

func (s *MediaService) SetAlt(ctx context.Context, creatorID int64, id, alt string) error {
	_, err := s.Store.Media.Update(ctx, map[string]any{"alt": domain.Truncate(alt, 300)}, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}

// Delete removes a file that no post or product uses.
func (s *MediaService) Delete(ctx context.Context, creatorID int64, id string) error {
	m, err := s.Store.Media.First(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	if err != nil {
		return err
	}
	used, err := s.Store.MediaInUse(ctx, id)
	if err != nil {
		return err
	}
	if used {
		return domain.Invalid("Tệp đang được dùng trong bài viết, tin nhắn hoặc sản phẩm")
	}
	if _, err := s.Store.Media.Delete(ctx, repository.Where("id = ?", id)); err != nil {
		return err
	}
	for _, p := range []string{m.Path, m.PosterPath, m.CaptionsPath} {
		if p != "" {
			_ = s.Files.Delete(p)
		}
	}
	return nil
}

// Usage returns the bytes stored by a page.
func (s *MediaService) Usage(ctx context.Context, creatorID int64) (int64, error) {
	return s.Store.StorageUsed(ctx, creatorID)
}
