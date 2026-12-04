package adapter

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"errors"
	"testing"
)

// fakeVideo starts a job (or not) and then fails.
type fakeVideo struct {
	calls *int
	start bool
}

func (f fakeVideo) CreateStreamChatRequest(*adaptercommon.ChatProps, globals.Hook) error { return nil }
func (f fakeVideo) CreateVideoRequest(props *adaptercommon.VideoProps, hook globals.Hook) error {
	*f.calls++
	if f.start && props.OnStarted != nil {
		if err := props.OnStarted("job-1"); err != nil {
			return err
		}
		return errors.New("xai video job job-1 timed out")
	}
	return errors.New("503 service unavailable")
}

type videoTestChannel struct{ billingTestChannel }

func (videoTestChannel) GetType() string { return "fake-video" }

// 19.66: a video the provider already started is not made again (each
// attempt may be paid); one that failed before starting is retried as before.
func TestVideoNotMadeAgainAfterStart(t *testing.T) {
	for _, start := range []bool{true, false} {
		calls := 0
		channelFactories["fake-video"] = func(globals.ChannelConfig) adaptercommon.Factory {
			return fakeVideo{calls: &calls, start: start}
		}
		started := 0
		props := &adaptercommon.VideoProps{OriginalModel: "grok-imagine-video"}
		props.OnStarted = func(string) error { started++; return nil }
		err := NewVideoRequest(videoTestChannel{}, props, func(*globals.Chunk) error { return nil })
		delete(channelFactories, "fake-video")

		if start {
			if calls != 1 || started != 1 || !IsVideoStartedError(err) || !IsSkipError(err) {
				t.Fatalf("started: calls=%d started=%d err=%v skip=%v", calls, started, err, IsSkipError(err))
			}
		} else if calls != 2 || started != 0 || IsVideoStartedError(err) || IsSkipError(err) {
			t.Fatalf("not started: calls=%d err=%v", calls, err)
		}
		if props.OnStarted == nil {
			t.Fatal("the caller's OnStarted must be kept")
		}
	}
}
