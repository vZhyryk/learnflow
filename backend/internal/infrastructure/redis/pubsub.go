package redis

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// Publish sends payload to every current subscriber of channel; nothing is stored for later ones.
func (ri *Instance) Publish(ctx context.Context, channel string, payload []byte) error {
	if err := ri.client.Publish(ctx, channel, payload).Err(); err != nil {
		return fmt.Errorf("redis.Publish: %w", err)
	}
	return nil
}

// Subscribe passes every message of channel to receive until ctx is done. subscribed runs on the first
// confirmation and again after each reconnect, when messages may have been missed.
func (ri *Instance) Subscribe(ctx context.Context, channel string, subscribed func(), receive func(payload []byte)) {
	sub := ri.client.Subscribe(ctx, channel)
	// Close only fails for an already closed subscription.
	defer func() { _ = sub.Close() }() //nolint:errcheck // nothing to do about it

	messages := sub.ChannelWithSubscriptions()
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-messages:
			if !ok {
				return
			}
			switch m := message.(type) {
			case *redis.Subscription:
				if m.Kind == "subscribe" {
					subscribed()
				}
			case *redis.Message:
				receive([]byte(m.Payload))
			}
		}
	}
}
