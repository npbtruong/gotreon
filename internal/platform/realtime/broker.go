// Package realtime fans events out to connected browsers (Server-Sent Events).
// With Redis the events reach every application instance.
package realtime

import (
	"context"
	"sync"

	"github.com/redis/go-redis/v9"
)

type Event struct {
	Name string
	Data string
}

type Broker interface {
	Publish(ctx context.Context, topic string, e Event)
	// Subscribe returns a channel that is closed when ctx is done.
	Subscribe(ctx context.Context, topics ...string) <-chan Event
	// Count is the number of local subscribers of a topic.
	Count(topic string) int
}

type Memory struct {
	mu   sync.RWMutex
	subs map[string]map[chan Event]struct{}
}

func NewMemory() *Memory { return &Memory{subs: map[string]map[chan Event]struct{}{}} }

func (b *Memory) Publish(_ context.Context, topic string, e Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs[topic] {
		select {
		case ch <- e:
		default: // a slow reader misses the event instead of blocking everybody
		}
	}
}

func (b *Memory) Subscribe(ctx context.Context, topics ...string) <-chan Event {
	ch := make(chan Event, 32)
	b.mu.Lock()
	for _, t := range topics {
		if b.subs[t] == nil {
			b.subs[t] = map[chan Event]struct{}{}
		}
		b.subs[t][ch] = struct{}{}
	}
	b.mu.Unlock()
	go func() {
		<-ctx.Done()
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, t := range topics {
			delete(b.subs[t], ch)
			if len(b.subs[t]) == 0 {
				delete(b.subs, t)
			}
		}
		close(ch)
	}()
	return ch
}

func (b *Memory) Count(topic string) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs[topic])
}

// Redis relays events through one pattern subscription into the local broker.
type Redis struct {
	*Memory
	rdb *redis.Client
}

const channelPrefix = "gotreon:rt:"

func NewRedis(ctx context.Context, rdb *redis.Client) *Redis {
	b := &Redis{Memory: NewMemory(), rdb: rdb}
	sub := rdb.PSubscribe(ctx, channelPrefix+"*")
	go func() {
		defer sub.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-sub.Channel():
				if !ok {
					return
				}
				name, data := split(msg.Payload)
				b.Memory.Publish(ctx, msg.Channel[len(channelPrefix):], Event{Name: name, Data: data})
			}
		}
	}()
	return b
}

func (b *Redis) Publish(ctx context.Context, topic string, e Event) {
	if err := b.rdb.Publish(ctx, channelPrefix+topic, e.Name+"\x00"+e.Data).Err(); err != nil {
		b.Memory.Publish(ctx, topic, e)
	}
}

func split(p string) (string, string) {
	for i := 0; i < len(p); i++ {
		if p[i] == 0 {
			return p[:i], p[i+1:]
		}
	}
	return "message", p
}
