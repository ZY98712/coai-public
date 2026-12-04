package conversation

import (
	"chat/auth"
	"container/list"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"chat/globals"
	"chat/utils"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// Pictures in a conversation (photos the user sent, images the model drew)
// are kept inside the messages as data URLs (data:image/png;base64,...),
// often 1–4 MB each. Opening a conversation used to send all of them at
// once, so a conversation with a few pictures took seconds to open (longer
// on a phone). Now the conversation is sent with a short signed link in
// place of each big picture, and the browser fetches the pictures by
// themselves, lazily, and keeps them in its cache. The conversation stored
// in the database is not changed; an edited message gets its pictures back
// before it is saved (restoreMedia), so the model still sees them.

// mediaMinBytes: smaller pictures stay inline (a link would not save much).
const mediaMinBytes = 16 << 10

// a link made by lightMessages, as the browser sends it back (with or
// without the site address in front)
var mediaLinkPattern = regexp.MustCompile(`(?:https?://[^\s()<>"']*?)?/conversation/media/(\d+)/(-?\d+)/([0-9a-f]{32})\.([0-9a-f]{32})\.([a-z0-9]{1,10})`)

// dataImage is a picture written as a data URL in a message:
// text[start:end] is "data:image/<kind>;base64,<payload>".
type dataImage struct {
	start, end    int
	kind, payload string
}

func isBase64Char(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '+' || c == '/'
}

func isKindChar(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '+' || c == '-'
}

// findDataImages lists the data-URL pictures of a text. A plain scan: a
// regular expression took about a second on a conversation with a few
// photos (megabytes of base64).
func findDataImages(text string) []dataImage {
	const prefix, marker = "data:image/", ";base64,"
	var found []dataImage
	for i := 0; i < len(text); {
		j := strings.Index(text[i:], prefix)
		if j < 0 {
			break
		}
		start := i + j
		k := start + len(prefix)
		n := 0
		for k+n < len(text) && n <= 20 && isKindChar(text[k+n]) {
			n++
		}
		if n == 0 || n > 20 || !strings.HasPrefix(text[k+n:], marker) {
			i = k
			continue
		}
		p := k + n + len(marker)
		e := p
		for e < len(text) && isBase64Char(text[e]) {
			e++
		}
		for pad := 0; pad < 2 && e < len(text) && text[e] == '='; pad++ {
			e++
		}
		if e == p {
			i = p
			continue
		}
		found = append(found, dataImage{start: start, end: e, kind: text[k : k+n], payload: text[p:e]})
		i = e
	}
	return found
}

func mediaHash(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:16])
}

func mediaSignature(userId, conversationId int64, hash string) string {
	mac := hmac.New(sha256.New, []byte("coai-media:"+viper.GetString("secret")))
	mac.Write([]byte(fmt.Sprintf("%d/%d/%s", userId, conversationId, hash)))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// mediaExt is the file type of a picture sent as a link; "" keeps it
// inline (an SVG drawing could run scripts if opened as a page, and other
// unusual types are left as they are).
func mediaExt(kind string) string {
	switch strings.ToLower(kind) {
	case "jpeg", "jpg", "pjpeg":
		return "jpg"
	case "png", "gif", "webp", "avif", "bmp":
		return strings.ToLower(kind)
	}
	return ""
}

func mediaType(ext string) string {
	if ext == "jpg" {
		return "image/jpeg"
	}
	return "image/" + ext
}

// mediaCache keeps recently used pictures (their base64 text), by hash,
// within a memory budget.
type mediaCache struct {
	mu     sync.Mutex
	budget int
	used   int
	order  *list.List
	items  map[string]*list.Element
}

type mediaItem struct {
	key     string
	payload string
}

var media = &mediaCache{budget: 96 << 20, order: list.New(), items: map[string]*list.Element{}}

func (m *mediaCache) put(key, payload string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.items[key]; ok {
		m.order.MoveToFront(e)
		return
	}
	if len(payload) > m.budget {
		return
	}
	// a copy: the payload is a slice of the whole conversation text
	m.items[key] = m.order.PushFront(&mediaItem{key: key, payload: strings.Clone(payload)})
	m.used += len(payload)
	for m.used > m.budget {
		last := m.order.Back()
		item := last.Value.(*mediaItem)
		m.order.Remove(last)
		delete(m.items, item.key)
		m.used -= len(item.payload)
	}
}

func (m *mediaCache) get(key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.items[key]; ok {
		m.order.MoveToFront(e)
		return e.Value.(*mediaItem).payload, true
	}
	return "", false
}

// forget removes the pictures of a deleted conversation (-1: all of the
// account's) from the cache.
func (m *mediaCache) forget(userId, conversationId int64) {
	prefix := fmt.Sprintf("%d/%d/", userId, conversationId)
	if conversationId < 0 {
		prefix = fmt.Sprintf("%d/", userId)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, e := range m.items {
		if strings.HasPrefix(key, prefix) {
			m.order.Remove(e)
			delete(m.items, key)
			m.used -= len(e.Value.(*mediaItem).payload)
		}
	}
}

func mediaKey(userId, conversationId int64, hash string) string {
	return fmt.Sprintf("%d/%d/%s", userId, conversationId, hash)
}

// lightMessages returns a copy of the messages with each big picture
// replaced by its link (path only; the website puts its API address in
// front), and remembers the pictures for MediaAPI.
func lightMessages(userId, conversationId int64, messages []globals.Message) []globals.Message {
	result := make([]globals.Message, len(messages))
	for i, message := range messages {
		result[i] = message
		if len(message.Content) < mediaMinBytes {
			continue
		}
		images := findDataImages(message.Content)
		if len(images) == 0 {
			continue
		}
		var b strings.Builder
		last := 0
		for _, image := range images {
			ext := mediaExt(image.kind)
			if image.end-image.start < mediaMinBytes || ext == "" {
				continue
			}
			hash := mediaHash(image.payload)
			media.put(mediaKey(userId, conversationId, hash), image.payload)
			b.WriteString(message.Content[last:image.start])
			fmt.Fprintf(&b, "/conversation/media/%d/%d/%s.%s.%s",
				userId, conversationId, hash, mediaSignature(userId, conversationId, hash), ext)
			last = image.end
		}
		if last > 0 {
			b.WriteString(message.Content[last:])
			result[i].Content = b.String()
		}
	}
	return result
}

// restoreMedia puts the pictures back into a message the browser sent
// (an edited message holds the links it was shown).
func restoreMedia(messages []globals.Message, content string) string {
	if !strings.Contains(content, "/conversation/media/") {
		return content
	}
	var found map[string]string
	return mediaLinkPattern.ReplaceAllStringFunc(content, func(link string) string {
		if found == nil {
			found = map[string]string{}
			for _, message := range messages {
				for _, image := range findDataImages(message.Content) {
					if image.end-image.start >= mediaMinBytes {
						found[mediaHash(image.payload)] = message.Content[image.start:image.end]
					}
				}
			}
		}
		parts := mediaLinkPattern.FindStringSubmatch(link)
		if original, ok := found[parts[3]]; ok {
			return original
		}
		return link
	})
}

var mediaLoading sync.Map // conversation key → *sync.Mutex

// findMedia gets a picture of a conversation: from the cache, or by
// reading the conversation again (after a restart, or when it was pushed
// out of the cache).
func findMedia(db *sql.DB, userId, conversationId int64, hash string) (string, bool) {
	key := mediaKey(userId, conversationId, hash)
	if payload, ok := media.get(key); ok {
		return payload, true
	}
	lock, _ := mediaLoading.LoadOrStore(fmt.Sprintf("%d/%d", userId, conversationId), &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()
	if payload, ok := media.get(key); ok {
		return payload, true
	}
	conversation := LoadConversation(db, userId, conversationId)
	if conversation == nil {
		return "", false
	}
	var wanted string
	for _, message := range conversation.Message {
		for _, image := range findDataImages(message.Content) {
			if image.end-image.start < mediaMinBytes {
				continue
			}
			h := mediaHash(image.payload)
			media.put(mediaKey(userId, conversationId, h), image.payload)
			if h == hash {
				wanted = image.payload
			}
		}
	}
	return wanted, wanted != ""
}

// MediaAPI serves one picture of a conversation:
// GET /conversation/media/:user/:conversation/:file (file = hash.signature.ext).
// The signature stands for the login (an <img> cannot send the token), so
// only the owner, who was given the link, can open it.
func MediaAPI(c *gin.Context) {
	userId, err1 := strconv.ParseInt(c.Param("user"), 10, 64)
	conversationId, err2 := strconv.ParseInt(c.Param("conversation"), 10, 64)
	parts := strings.Split(c.Param("file"), ".")
	if err1 != nil || err2 != nil || len(parts) != 3 || len(parts[0]) != 32 {
		c.Status(http.StatusNotFound)
		return
	}
	hash, signature, ext := parts[0], parts[1], parts[2]
	if ext == "" || mediaExt(ext) != ext {
		c.Status(http.StatusNotFound)
		return
	}
	if !hmac.Equal([]byte(signature), []byte(mediaSignature(userId, conversationId, hash))) {
		c.Status(http.StatusNotFound)
		return
	}
	if c.GetHeader("If-None-Match") == `"`+hash+`"` {
		c.Status(http.StatusNotModified)
		return
	}
	// a picture kept as a file (19.79): sent from the file, the
	// conversation is not read (only checked to still be there: a deleted
	// conversation's links stop working, as before)
	if data, err := os.ReadFile(mediaFile(userId, hash, ext)); err == nil &&
		Exists(utils.GetDBFromContext(c), userId, conversationId) {
		c.Header("Cache-Control", "private, max-age=31536000, immutable")
		c.Header("ETag", `"`+hash+`"`)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Data(http.StatusOK, mediaType(ext), data)
		return
	}
	payload, ok := findMedia(utils.GetDBFromContext(c), userId, conversationId, hash)
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	header := c.Writer.Header()
	// the same link always shows the same picture
	header.Set("Cache-Control", "private, max-age=31536000, immutable")
	header.Set("ETag", `"`+hash+`"`)
	header.Set("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, mediaType(ext), data)
}

// a deleted account's picture links stop working at once (19.71: they kept
// serving from the cache until it was evicted)
func init() {
	auth.AfterAccountDeleted = append(auth.AfterAccountDeleted, func(userID int64) { media.forget(userID, -1) })
}
