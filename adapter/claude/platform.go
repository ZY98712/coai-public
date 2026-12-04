package claude

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/golang-jwt/jwt/v4"
)

// Claude through a cloud provider (19.64), used as backup lines when the
// Claude API fails:
//
//   - Amazon Bedrock ("bedrock"): the Messages API on the bedrock-mantle
//     endpoint, https://bedrock-mantle.{region}.api.aws/anthropic/v1/messages.
//     Same body and SSE stream; model IDs carry an "anthropic." prefix.
//     Secret: a Bedrock API key (bearer token), or "ACCESS_KEY_ID|SECRET_KEY"
//     of an IAM user (requests are signed with SigV4, service bedrock-mantle).
//   - Google Vertex AI ("vertex"): .../publishers/anthropic/models/{model}:
//     streamRawPredict. The model is in the URL, not the body, and the body
//     carries anthropic_version. Secret: a service account key (JSON); the
//     site signs in with it and keeps the access token for an hour.
//
// The request body is the Claude Messages API's either way, so the same code
// builds it; only the address, the sign-in and two body fields change.
const (
	PlatformAnthropic = "claude"
	PlatformBedrock   = "bedrock"
	PlatformVertex    = "vertex"

	vertexVersion = "vertex-2023-10-16" // the 2023-06-01 API, as Vertex names it
)

// ErrUnsupportedOnPlatform: the request uses something the backup line does
// not offer; the next line is tried instead.
var ErrUnsupportedOnPlatform = errors.New("not supported on this line")

// IsBackupPlatform tells whether a channel type is a cloud backup line.
func IsBackupPlatform(channelType string) bool {
	return channelType == PlatformBedrock || channelType == PlatformVertex
}

// Upstream is one line serving Claude.
type Upstream struct {
	Platform string
	Endpoint string
	Secret   string
}

// Prepared is a request ready to send.
type Prepared struct {
	URL     string
	Headers map[string]string
	Body    []byte
}

// Prepare turns a Claude Messages request body into the request this line
// takes. suffix is "" or "/count_tokens"; version and beta are the
// anthropic-version / anthropic-beta values to pass on ("" for none).
func (u Upstream) Prepare(ctx context.Context, model string, body []byte, stream bool, suffix, version, beta string) (*Prepared, error) {
	if version == "" {
		version = "2023-06-01"
	}
	switch u.Platform {
	case PlatformBedrock:
		return u.prepareBedrock(ctx, model, body, suffix, version, beta)
	case PlatformVertex:
		if suffix != "" {
			return nil, ErrUnsupportedOnPlatform // token counting: Claude API only
		}
		return u.prepareVertex(ctx, model, body, stream, beta)
	}
	headers := map[string]string{
		"content-type":      "application/json",
		"anthropic-version": version,
		"x-api-key":         u.Secret,
	}
	if beta != "" {
		headers["anthropic-beta"] = beta
	}
	return &Prepared{URL: anthropicMessagesURL(u.Endpoint, suffix), Headers: headers, Body: body}, nil
}

func anthropicMessagesURL(endpoint, suffix string) string {
	endpoint = strings.TrimSuffix(strings.TrimSpace(endpoint), "/")
	endpoint = strings.TrimSuffix(endpoint, "/v1")
	return endpoint + "/v1/messages" + suffix
}

// --- Amazon Bedrock -------------------------------------------------------

var bedrockHost = regexp.MustCompile(`^bedrock-mantle\.([a-z0-9-]+)\.api\.aws$`)

// BedrockModel adds the "anthropic." prefix Bedrock model IDs carry
// (claude-sonnet-5-5 -> anthropic.claude-sonnet-5-5). An ID that already
// names a provider is left as it is.
func BedrockModel(model string) string {
	if model == "" || strings.Contains(model, ".") {
		return model
	}
	return "anthropic." + model
}

func bedrockBase(endpoint string) (string, string, error) {
	endpoint = strings.TrimSuffix(strings.TrimSpace(endpoint), "/")
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return "", "", fmt.Errorf("bedrock: the address should look like https://bedrock-mantle.us-east-1.api.aws")
	}
	region := ""
	if m := bedrockHost.FindStringSubmatch(parsed.Hostname()); m != nil {
		region = m[1]
	}
	base := strings.TrimSuffix(endpoint, "/v1/messages")
	base = strings.TrimSuffix(base, "/v1")
	if !strings.HasSuffix(base, "/anthropic") {
		base += "/anthropic"
	}
	return base, region, nil
}

func (u Upstream) prepareBedrock(ctx context.Context, model string, body []byte, suffix, version, beta string) (*Prepared, error) {
	base, region, err := bedrockBase(u.Endpoint)
	if err != nil {
		return nil, err
	}
	payload, err := setModel(body, BedrockModel(model))
	if err != nil {
		return nil, err
	}
	p := &Prepared{URL: base + "/v1/messages" + suffix, Body: payload, Headers: map[string]string{
		"content-type":      "application/json",
		"anthropic-version": version,
	}}
	if beta != "" {
		p.Headers["anthropic-beta"] = beta
	}

	secret := strings.TrimSpace(u.Secret)
	parts := strings.Split(secret, "|")
	if len(parts) < 2 {
		p.Headers["authorization"] = "Bearer " + secret // a Bedrock API key
		return p, nil
	}
	// an IAM access key: sign the request (SigV4, service bedrock-mantle)
	if region == "" && len(parts) >= 3 && !strings.Contains(parts[2], "=") {
		region = strings.TrimSpace(parts[2])
	}
	if region == "" {
		return nil, errors.New("bedrock: cannot tell the AWS region from the address")
	}
	creds := aws.Credentials{AccessKeyID: strings.TrimSpace(parts[0]), SecretAccessKey: strings.TrimSpace(parts[1])}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.URL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	if err := v4.NewSigner().SignHTTP(ctx, creds, req, hash, "bedrock-mantle", region, time.Now()); err != nil {
		return nil, fmt.Errorf("bedrock: cannot sign the request: %w", err)
	}
	for k, values := range req.Header {
		if len(values) > 0 {
			p.Headers[k] = values[0]
		}
	}
	return p, nil
}

// --- Google Vertex AI -----------------------------------------------------

type serviceAccount struct {
	Type        string `json:"type"`
	ProjectID   string `json:"project_id"`
	PrivateKey  string `json:"private_key"`
	ClientEmail string `json:"client_email"`
	TokenURI    string `json:"token_uri"`
}

func parseServiceAccount(secret string) (*serviceAccount, error) {
	var sa serviceAccount
	if err := json.Unmarshal([]byte(strings.TrimSpace(secret)), &sa); err != nil || sa.PrivateKey == "" || sa.ClientEmail == "" {
		return nil, errors.New("vertex: the key should be the service account JSON file (with private_key and client_email)")
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}
	return &sa, nil
}

// vertexLocation: the location an Agent Platform host serves (global,
// us / eu multi-region, or a region).
func vertexLocation(host string) string {
	switch {
	case host == "aiplatform.googleapis.com":
		return "global"
	case strings.HasPrefix(host, "aiplatform.") && strings.HasSuffix(host, ".rep.googleapis.com"):
		return strings.TrimSuffix(strings.TrimPrefix(host, "aiplatform."), ".rep.googleapis.com")
	case strings.HasSuffix(host, "-aiplatform.googleapis.com"):
		return strings.TrimSuffix(host, "-aiplatform.googleapis.com")
	}
	return "global"
}

// vertexURL builds .../projects/{p}/locations/{l}/publishers/anthropic/models/{m}:{method}.
// The address may be just the host (the project comes from the key) or
// already name the project and location.
func vertexURL(endpoint, project, model, method string) (string, error) {
	endpoint = strings.TrimSuffix(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		endpoint = "https://aiplatform.googleapis.com"
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" {
		return "", errors.New("vertex: the address should look like https://aiplatform.googleapis.com")
	}
	prefix := endpoint
	if !strings.Contains(parsed.Path, "/projects/") {
		if project == "" {
			return "", errors.New("vertex: the key has no project_id")
		}
		origin := parsed.Scheme + "://" + parsed.Host
		prefix = fmt.Sprintf("%s/v1/projects/%s/locations/%s", origin, project, vertexLocation(parsed.Hostname()))
	}
	return fmt.Sprintf("%s/publishers/anthropic/models/%s:%s", prefix, url.PathEscape(model), method), nil
}

func (u Upstream) prepareVertex(ctx context.Context, model string, body []byte, stream bool, beta string) (*Prepared, error) {
	sa, err := parseServiceAccount(u.Secret)
	if err != nil {
		return nil, err
	}
	method := "rawPredict"
	if stream {
		method = "streamRawPredict"
	}
	address, err := vertexURL(u.Endpoint, sa.ProjectID, model, method)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, fmt.Errorf("vertex: invalid request body: %w", err)
	}
	delete(fields, "model")
	if _, ok := fields["anthropic_version"]; !ok {
		fields["anthropic_version"] = json.RawMessage(`"` + vertexVersion + `"`)
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	token, err := vertexToken(ctx, sa)
	if err != nil {
		return nil, err
	}
	p := &Prepared{URL: address, Body: payload, Headers: map[string]string{
		"content-type":  "application/json",
		"authorization": "Bearer " + token,
	}}
	if beta != "" {
		p.Headers["anthropic-beta"] = beta
	}
	return p, nil
}

type cachedToken struct {
	value   string
	expires time.Time
}

var (
	tokenMu    sync.Mutex
	tokenCache = map[string]cachedToken{}
	tokenHTTP  = &http.Client{Timeout: 20 * time.Second}
)

// vertexToken signs in with the service account (OAuth 2.0 JWT bearer grant)
// and keeps the access token until 5 minutes before it ends.
func vertexToken(ctx context.Context, sa *serviceAccount) (string, error) {
	sum := sha256.Sum256([]byte(sa.ClientEmail + "\x00" + sa.PrivateKey))
	key := hex.EncodeToString(sum[:])
	tokenMu.Lock()
	if t, ok := tokenCache[key]; ok && time.Now().Before(t.expires) {
		tokenMu.Unlock()
		return t.value, nil
	}
	tokenMu.Unlock()

	private, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return "", fmt.Errorf("vertex: cannot read the service account key: %w", err)
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":   sa.ClientEmail,
		"scope": "https://www.googleapis.com/auth/cloud-platform",
		"aud":   sa.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}).SignedString(private)
	if err != nil {
		return "", fmt.Errorf("vertex: cannot sign in: %w", err)
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sa.TokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := tokenHTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("vertex: cannot sign in: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(data, &result)
	if resp.StatusCode != http.StatusOK || result.AccessToken == "" {
		reason := strings.TrimSpace(result.Error + " " + result.Description)
		if reason == "" {
			reason = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", fmt.Errorf("vertex: sign-in refused (%s); check the service account key", reason)
	}
	life := time.Duration(result.ExpiresIn) * time.Second
	if life <= 0 {
		life = time.Hour
	}
	tokenMu.Lock()
	tokenCache[key] = cachedToken{value: result.AccessToken, expires: now.Add(life - 5*time.Minute)}
	tokenMu.Unlock()
	return result.AccessToken, nil
}

// --- what the backup lines do not offer ------------------------------------

// Unsupported says why this line cannot take the request ("" when it can):
// server-side tools a provider does not run, Files API or URL sources,
// server-side fallbacks, threads, fast mode, data residency. Such requests
// stay on the Claude API instead of failing on the backup line.
func Unsupported(platform string, body []byte) string {
	if !IsBackupPlatform(platform) {
		return ""
	}
	var request map[string]json.RawMessage
	if json.Unmarshal(body, &request) != nil {
		return ""
	}
	for _, field := range []string{"fallbacks", "mcp_servers", "container", "thread", "inference_geo", "speed"} {
		if raw, ok := request[field]; ok && string(raw) != "null" {
			return field
		}
	}
	var tools []struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(request["tools"], &tools)
	for _, t := range tools {
		switch {
		case t.Type == "":
		case strings.HasPrefix(t.Type, "web_search_"):
			if platform == PlatformBedrock || t.Type != "web_search_20250305" {
				return t.Type
			}
		case strings.HasPrefix(t.Type, "web_fetch_"), strings.HasPrefix(t.Type, "code_execution_"),
			strings.HasPrefix(t.Type, "advisor_"), t.Type == "mcp_toolset":
			return t.Type
		}
	}
	var messages interface{}
	_ = json.Unmarshal(request["messages"], &messages)
	if remoteSource(messages) {
		return "url or file source"
	}
	return ""
}

// remoteSource finds an image or document given by URL or by Files API id.
func remoteSource(v interface{}) bool {
	switch x := v.(type) {
	case map[string]interface{}:
		if src, ok := x["source"].(map[string]interface{}); ok {
			if t, _ := src["type"].(string); t == "url" || t == "file" {
				return true
			}
		}
		for _, child := range x {
			if remoteSource(child) {
				return true
			}
		}
	case []interface{}:
		for _, child := range x {
			if remoteSource(child) {
				return true
			}
		}
	}
	return false
}

// setModel replaces "model" in a request body.
func setModel(body []byte, model string) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, fmt.Errorf("invalid request body: %w", err)
	}
	encoded, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	fields["model"] = encoded
	return json.Marshal(fields)
}
