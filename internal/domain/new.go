package domain

// Constructors set the "on by default" flags. They are not GORM column defaults
// because GORM would silently replace an explicit false with the default.

func NewUser(email, username, name string) *User {
	return &User{Email: email, Username: username, DisplayName: name, Status: UserActive, Locale: "vi", Country: "VN",
		ShowMemberships: true, ProfilePublic: true, AllowMessages: true}
}

func NewCreator(userID int64, slug, name string) *Creator {
	return &Creator{UserID: userID, Slug: slug, Name: name, Status: CreatorDraft, Currency: "USD", AccentColor: "#176B55", Layout: "grid",
		ShowMemberCount: true, HoldLinks: true, AllowGifts: true, AllowDiscovery: true, CommentPolicy: AccessMembers, MessagePolicy: AccessMembers}
}

func NewMembership(userID, creatorID int64) *Membership {
	return &Membership{UserID: userID, CreatorID: creatorID, Kind: KindFree, Status: MemberActive, Cadence: Monthly,
		JoinedAt: Now(), EmailPosts: true, NotifyPosts: true}
}

func NewPost(creatorID, authorID int64, kind string) *Post {
	return &Post{CreatorID: creatorID, AuthorID: authorID, Kind: kind, Status: PostDraft, Access: AccessPublic, AllowComments: true, EmailMembers: true}
}
