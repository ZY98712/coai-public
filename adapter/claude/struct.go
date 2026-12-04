package claude

import (
	factory "chat/adapter/common"
	"chat/globals"
)

type ChatInstance struct {
	Endpoint string
	ApiKey   string
	Platform string // "" or claude, bedrock, vertex (platform.go)
}

func NewChatInstance(endpoint, apiKey string) *ChatInstance {
	return &ChatInstance{
		Endpoint: endpoint,
		ApiKey:   apiKey,
	}
}

func NewChatInstanceFromConfig(conf globals.ChannelConfig) factory.Factory {
	return NewChatInstance(
		conf.GetEndpoint(),
		conf.GetRandomSecret(),
	)
}

// NewBedrockFromConfig: Claude on Amazon Bedrock (19.64, backup line).
func NewBedrockFromConfig(conf globals.ChannelConfig) factory.Factory {
	instance := NewChatInstance(conf.GetEndpoint(), conf.GetRandomSecret())
	instance.Platform = PlatformBedrock
	return instance
}

// NewVertexFromConfig: Claude on Google Vertex AI (19.64, backup line). The
// secret is a service account JSON key, which is one secret even when it
// spans several lines.
func NewVertexFromConfig(conf globals.ChannelConfig) factory.Factory {
	secret := conf.GetRandomSecret()
	if whole, ok := conf.(interface{ GetSecret() string }); ok {
		secret = whole.GetSecret()
	}
	instance := NewChatInstance(conf.GetEndpoint(), secret)
	instance.Platform = PlatformVertex
	return instance
}

func (c *ChatInstance) upstream() Upstream {
	platform := c.Platform
	if platform == "" {
		platform = PlatformAnthropic
	}
	return Upstream{Platform: platform, Endpoint: c.GetEndpoint(), Secret: c.GetApiKey()}
}

func (c *ChatInstance) GetEndpoint() string {
	return c.Endpoint
}

func (c *ChatInstance) GetApiKey() string {
	return c.ApiKey
}
