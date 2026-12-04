package manager

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRelayErrorStatus(t *testing.T) {
	cases := []struct {
		errType string
		err     error
		want    int
	}{
		{"invalid_request_error", errors.New("prompt is required"), http.StatusBadRequest},
		{"authentication_error", errors.New("access denied for invalid api key"), http.StatusUnauthorized},
		{"permission_error", errors.New("this key cannot use the model"), http.StatusForbidden},
		{"access_denied_error", errors.New("relay api is denied of access"), http.StatusForbidden},
		{"quota_exceeded_error", errors.New("not enough points"), http.StatusForbidden},
		{"chatnio_api_error", errors.New("cannot find channel for model gpt-9"), http.StatusNotFound},
		{"chatnio_api_error", errors.New("upstream timeout"), http.StatusBadGateway},
		{"image_generation_error", errors.New("no image generated"), http.StatusBadGateway},
	}
	for _, c := range cases {
		if got := relayErrorStatus(c.errType, c.err); got != c.want {
			t.Errorf("%s %q: got %d, want %d", c.errType, c.err, got, c.want)
		}
	}

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	sendErrorResponse(ctx, errors.New("prompt is required"), "invalid_request_error")
	if w.Code != http.StatusBadRequest || w.Body.String() != `{"error":{"message":"prompt is required","type":"invalid_request_error"}}` {
		t.Fatalf("response: %d %s", w.Code, w.Body.String())
	}
}
