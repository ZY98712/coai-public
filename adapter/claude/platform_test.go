package claude

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/golang-jwt/jwt/v4"
)

var sampleBody = []byte(`{"model":"claude-sonnet-5-5","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)

func TestAnthropicLine(t *testing.T) {
	p, err := Upstream{Platform: PlatformAnthropic, Endpoint: "https://api.anthropic.com/v1/", Secret: "sk-test"}.
		Prepare(context.Background(), "claude-sonnet-5-5", sampleBody, true, "", "", "beta-x")
	if err != nil {
		t.Fatal(err)
	}
	if p.URL != "https://api.anthropic.com/v1/messages" || p.Headers["x-api-key"] != "sk-test" ||
		p.Headers["anthropic-version"] != "2023-06-01" || p.Headers["anthropic-beta"] != "beta-x" || string(p.Body) != string(sampleBody) {
		t.Fatalf("anthropic: %+v", p)
	}
}

func TestBedrockBearer(t *testing.T) {
	for _, endpoint := range []string{
		"https://bedrock-mantle.us-east-1.api.aws",
		"https://bedrock-mantle.us-east-1.api.aws/",
		"https://bedrock-mantle.us-east-1.api.aws/anthropic",
		"https://bedrock-mantle.us-east-1.api.aws/anthropic/v1",
	} {
		p, err := Upstream{Platform: PlatformBedrock, Endpoint: endpoint, Secret: " ABSKtoken123 \n"}.
			Prepare(context.Background(), "claude-sonnet-5-5", sampleBody, true, "", "2023-06-01", "")
		if err != nil {
			t.Fatal(err)
		}
		if p.URL != "https://bedrock-mantle.us-east-1.api.aws/anthropic/v1/messages" {
			t.Fatalf("%s -> %s", endpoint, p.URL)
		}
		if p.Headers["authorization"] != "Bearer ABSKtoken123" || p.Headers["anthropic-version"] != "2023-06-01" {
			t.Fatalf("headers: %v", p.Headers)
		}
		var body map[string]interface{}
		_ = json.Unmarshal(p.Body, &body)
		if body["model"] != "anthropic.claude-sonnet-5-5" || body["max_tokens"] != float64(100) {
			t.Fatalf("body: %s", p.Body)
		}
	}
	if BedrockModel("anthropic.claude-opus-5-5") != "anthropic.claude-opus-5-5" || BedrockModel("claude-opus-5-5") != "anthropic.claude-opus-5-5" {
		t.Fatal("model prefix")
	}
	p, _ := Upstream{Platform: PlatformBedrock, Endpoint: "https://bedrock-mantle.eu-west-1.api.aws", Secret: "k"}.
		Prepare(context.Background(), "claude-sonnet-5-5", sampleBody, false, "/count_tokens", "", "")
	if p.URL != "https://bedrock-mantle.eu-west-1.api.aws/anthropic/v1/messages/count_tokens" {
		t.Fatalf("count tokens: %s", p.URL)
	}
}

func TestBedrockSigV4(t *testing.T) {
	p, err := Upstream{Platform: PlatformBedrock, Endpoint: "https://bedrock-mantle.ap-northeast-1.api.aws", Secret: "AKIDEXAMPLE|wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY"}.
		Prepare(context.Background(), "claude-haiku-5-5", sampleBody, true, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	auth := p.Headers["Authorization"]
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/") || !strings.Contains(auth, "/ap-northeast-1/bedrock-mantle/aws4_request") ||
		!strings.Contains(auth, "Signature=") || p.Headers["X-Amz-Date"] == "" {
		t.Fatalf("not signed: %v", p.Headers)
	}
	if _, ok := p.Headers["authorization"]; ok {
		t.Fatal("bearer header left on a signed request")
	}
	if _, err := (Upstream{Platform: PlatformBedrock, Endpoint: "https://proxy.example.com", Secret: "AK|SK"}).
		Prepare(context.Background(), "claude-haiku-5-5", sampleBody, true, "", "", ""); err == nil {
		t.Fatal("signed request without a region")
	}
	if _, err := (Upstream{Platform: PlatformBedrock, Endpoint: "https://proxy.example.com", Secret: "AK|SK|us-west-2"}).
		Prepare(context.Background(), "claude-haiku-5-5", sampleBody, true, "", "", ""); err != nil {
		t.Fatalf("region in the key: %v", err)
	}
}

func testServiceAccount(t *testing.T, tokenURI string) (string, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: mustPKCS8(t, key)})
	sa, _ := json.MarshalIndent(map[string]string{
		"type": "service_account", "project_id": "my-proj", "private_key": string(pemKey),
		"client_email": "coai@my-proj.iam.gserviceaccount.com", "token_uri": tokenURI,
	}, "", "  ")
	return string(sa), key
}

func mustPKCS8(t *testing.T, key *rsa.PrivateKey) []byte {
	b, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVertex(t *testing.T) {
	var calls int32
	var key *rsa.PrivateKey
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
			http.Error(w, `{"error":"unsupported_grant_type"}`, 400)
			return
		}
		claims := jwt.MapClaims{}
		if _, err := jwt.ParseWithClaims(r.Form.Get("assertion"), claims, func(*jwt.Token) (interface{}, error) { return &key.PublicKey, nil }); err != nil ||
			claims["iss"] != "coai@my-proj.iam.gserviceaccount.com" || claims["scope"] != "https://www.googleapis.com/auth/cloud-platform" {
			http.Error(w, `{"error":"invalid_grant","error_description":"bad assertion"}`, 400)
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"ya29.test","expires_in":3599,"token_type":"Bearer"}`))
	}))
	defer server.Close()
	sa, k := testServiceAccount(t, server.URL)
	key = k

	cases := map[string]string{
		"":                                   "https://aiplatform.googleapis.com/v1/projects/my-proj/locations/global/publishers/anthropic/models/claude-sonnet-5-5:streamRawPredict",
		"https://aiplatform.googleapis.com/": "https://aiplatform.googleapis.com/v1/projects/my-proj/locations/global/publishers/anthropic/models/claude-sonnet-5-5:streamRawPredict",
		"https://aiplatform.us.rep.googleapis.com":                             "https://aiplatform.us.rep.googleapis.com/v1/projects/my-proj/locations/us/publishers/anthropic/models/claude-sonnet-5-5:streamRawPredict",
		"https://us-east5-aiplatform.googleapis.com":                           "https://us-east5-aiplatform.googleapis.com/v1/projects/my-proj/locations/us-east5/publishers/anthropic/models/claude-sonnet-5-5:streamRawPredict",
		"https://aiplatform.googleapis.com/v1/projects/other/locations/global": "https://aiplatform.googleapis.com/v1/projects/other/locations/global/publishers/anthropic/models/claude-sonnet-5-5:streamRawPredict",
	}
	for endpoint, want := range cases {
		p, err := Upstream{Platform: PlatformVertex, Endpoint: endpoint, Secret: sa}.
			Prepare(context.Background(), "claude-sonnet-5-5", sampleBody, true, "", "2023-06-01", "b1")
		if err != nil {
			t.Fatal(err)
		}
		if p.URL != want {
			t.Fatalf("%q -> %s", endpoint, p.URL)
		}
		if p.Headers["authorization"] != "Bearer ya29.test" || p.Headers["anthropic-beta"] != "b1" {
			t.Fatalf("headers: %v", p.Headers)
		}
		var body map[string]interface{}
		_ = json.Unmarshal(p.Body, &body)
		if _, has := body["model"]; has || body["anthropic_version"] != "vertex-2023-10-16" || body["stream"] != true {
			t.Fatalf("body: %s", p.Body)
		}
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("the token was fetched %d times, want once (kept for an hour)", n)
	}
	p, _ := Upstream{Platform: PlatformVertex, Secret: sa}.Prepare(context.Background(), "claude-haiku-5-5", sampleBody, false, "", "", "")
	if !strings.HasSuffix(p.URL, "/models/claude-haiku-5-5:rawPredict") {
		t.Fatalf("non-stream: %s", p.URL)
	}
	if _, err := (Upstream{Platform: PlatformVertex, Secret: sa}).Prepare(context.Background(), "claude-haiku-5-5", sampleBody, false, "/count_tokens", "", ""); err != ErrUnsupportedOnPlatform {
		t.Fatalf("count tokens on vertex: %v", err)
	}
	if _, err := (Upstream{Platform: PlatformVertex, Secret: "not json"}).Prepare(context.Background(), "m", sampleBody, true, "", "", ""); err == nil {
		t.Fatal("bad key accepted")
	}
	// a refused sign-in says why
	bad, _ := testServiceAccount(t, server.URL) // signed with a key the server does not know
	_, err := Upstream{Platform: PlatformVertex, Secret: bad}.Prepare(context.Background(), "m", sampleBody, true, "", "", "")
	if err == nil || !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatalf("refused sign-in: %v", err)
	}
}

func TestUnsupported(t *testing.T) {
	body := func(extra string) []byte {
		return []byte(`{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]` + extra + `}`)
	}
	cases := []struct {
		platform, extra string
		blocked         bool
	}{
		{PlatformAnthropic, `,"tools":[{"type":"web_fetch_20260209","name":"web_fetch"}]`, false},
		{PlatformBedrock, ``, false},
		{PlatformVertex, ``, false},
		{PlatformBedrock, `,"tools":[{"name":"get_weather","input_schema":{"type":"object"}}]`, false},
		{PlatformBedrock, `,"tools":[{"type":"web_search_20250305","name":"web_search"}]`, true},
		{PlatformVertex, `,"tools":[{"type":"web_search_20250305","name":"web_search"}]`, false},
		{PlatformVertex, `,"tools":[{"type":"web_search_20260209","name":"web_search"}]`, true},
		{PlatformVertex, `,"tools":[{"type":"web_fetch_20260209","name":"web_fetch"}]`, true},
		{PlatformBedrock, `,"tools":[{"type":"code_execution_20260521","name":"code_execution"}]`, true},
		{PlatformVertex, `,"tools":[{"type":"computer_toolset_20260801"}]`, false},
		{PlatformBedrock, `,"fallbacks":"default"`, true},
		{PlatformVertex, `,"speed":"fast"`, true},
		{PlatformVertex, `,"inference_geo":"us"`, true},
		{PlatformBedrock, `,"mcp_servers":[{"type":"url","url":"https://x","name":"x"}]`, true},
	}
	for _, c := range cases {
		if got := Unsupported(c.platform, body(c.extra)) != ""; got != c.blocked {
			t.Errorf("%s %s: blocked %v, want %v", c.platform, c.extra, got, c.blocked)
		}
	}
	urlImage := []byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":[{"type":"image","source":{"type":"url","url":"https://x/y.png"}}]}]}]}`)
	if Unsupported(PlatformVertex, urlImage) == "" || Unsupported(PlatformBedrock, urlImage) == "" {
		t.Error("an image by URL is not offered by the backup lines")
	}
	b64 := []byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA=="}}]}]}`)
	if Unsupported(PlatformVertex, b64) != "" {
		t.Error("base64 images are fine")
	}
}
