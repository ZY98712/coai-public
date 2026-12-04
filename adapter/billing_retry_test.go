package adapter

import (
	"chat/adapter/common"
	"chat/globals"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

type billingTestChannel struct {
	globals.ChannelConfig
	endpoint string
}

func (c billingTestChannel) GetType() string                 { return globals.OpenAIChannelType }
func (c billingTestChannel) GetEndpoint() string             { return c.endpoint }
func (c billingTestChannel) GetRandomSecret() string         { return "unused" }
func (c billingTestChannel) GetModelReflect(s string) string { return s }
func (c billingTestChannel) GetProxy() globals.ProxyConfig   { return globals.ProxyConfig{} }
func (c billingTestChannel) GetRetry() int                   { return 2 }
func (c billingTestChannel) ProcessError(err error) error    { return err }

func TestNoRetryOrFailoverAfterPartialContent(t *testing.T) {
	for _, partial := range []bool{false, true} {
		attempts := 0
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts++
			if partial {
				fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`)
			}
			fmt.Fprintln(w, `data: {"error":{"message":"failed","type":"server_error"}}`)
		}))
		err := NewChatRequest(billingTestChannel{endpoint: s.URL}, &adaptercommon.ChatProps{OriginalModel: "gpt-4"}, func(*globals.Chunk) error { return nil })
		s.Close()
		want := 2
		if partial {
			want = 1
		}
		if err == nil || attempts != want || IsSkipError(err) != partial || !IsAvailableError(err) {
			t.Fatalf("partial=%v attempts=%d err=%v", partial, attempts, err)
		}
	}
}
