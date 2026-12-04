package conversation

import (
	"chat/globals"
	"database/sql"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Pictures kept as files (19.79, decided by the site owner). A picture in a
// message (a photo the user sent, an image the model drew) was saved inside
// the conversation as a data URL, 1–4 MB each: on the live site 7
// conversations with pictures made 51 MB of the database, one of them 20
// MB, and every daily backup carried all of it. Now each big picture is
// written once per account to storage/media/<user>/<hash>.<ext> (the
// storage volume, backed up daily with the other files) and the stored
// message keeps a short reference. Loading a conversation puts the picture
// back, so everything else (the model seeing earlier pictures, sharing,
// editing, the signed links of media.go) works as before; who can see a
// picture does not change. Switch "storage.mediafiles" (on by default);
// turned off, new pictures are kept inline again and stored ones keep
// loading from their files.

// mediaRef is what a stored message holds in place of a picture:
// "coai-media:<kind>:<hash>" (kind as written in the data URL, hash =
// mediaHash of the picture's base64).
const mediaRefPrefix = "coai-media:"

var mediaRefPattern = regexp.MustCompile(`coai-media:([A-Za-z0-9.+-]{1,20}):([0-9a-f]{32})`)

// maxStoredMediaBytes: the pictures one account may keep as files; past it
// new pictures stay inline.
const maxStoredMediaBytes = 2 << 30

// MediaFilesEnabled tells whether new pictures are saved as files.
func MediaFilesEnabled() bool {
	if !viper.IsSet("storage.mediafiles") {
		return true
	}
	return viper.GetBool("storage.mediafiles")
}

func mediaDir(userID int64) string {
	return filepath.Join("storage", "media", strconv.FormatInt(userID, 10))
}

func mediaFile(userID int64, hash, ext string) string {
	return filepath.Join(mediaDir(userID), hash+"."+ext)
}

func mediaDirBytes(userID int64) int64 {
	var total int64
	entries, _ := os.ReadDir(mediaDir(userID))
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			total += info.Size()
		}
	}
	return total
}

// decodePicture reads a data URL's base64 (with or without padding) and
// returns the bytes and their standard base64 text.
func decodePicture(payload string) ([]byte, string, bool) {
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(payload, "="))
		if err != nil {
			return nil, "", false
		}
	}
	return data, base64.StdEncoding.EncodeToString(data), true
}

// writeMediaFile stores a picture once (written to a temporary name first,
// so a half-written file is never read).
func writeMediaFile(userID int64, hash, ext string, data []byte) error {
	path := mediaFile(userID, hash, ext)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(mediaDir(userID), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, time.Now().UnixNano())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// storeMediaText returns text with its big pictures replaced by references
// (written to files), and how many were moved. A picture that cannot be
// stored stays inline.
func storeMediaText(userID int64, text string, budget *int64) (string, int) {
	if userID <= 0 || len(text) < mediaMinBytes {
		return text, 0
	}
	images := findDataImages(text)
	if len(images) == 0 {
		return text, 0
	}
	var b strings.Builder
	last, moved := 0, 0
	for _, image := range images {
		ext := mediaExt(image.kind)
		if image.end-image.start < mediaMinBytes || ext == "" {
			continue
		}
		hash := mediaHash(image.payload)
		if _, err := os.Stat(mediaFile(userID, hash, ext)); err != nil {
			data, canonical, ok := decodePicture(image.payload)
			if !ok || len(data) == 0 {
				continue
			}
			hash = mediaHash(canonical)
			if _, err := os.Stat(mediaFile(userID, hash, ext)); err != nil {
				if *budget < int64(len(data)) {
					continue // the account's room for pictures is used up
				}
				if err := writeMediaFile(userID, hash, ext, data); err != nil {
					globals.Warn(fmt.Sprintf("[media] cannot store a picture of user %d: %s", userID, err.Error()))
					continue
				}
				*budget -= int64(len(data))
			}
		}
		b.WriteString(text[last:image.start])
		b.WriteString(mediaRefPrefix + image.kind + ":" + hash)
		last = image.end
		moved++
	}
	if moved == 0 {
		return text, 0
	}
	b.WriteString(text[last:])
	return b.String(), moved
}

// storedMessages is the copy of the messages written to the database: big
// pictures as references when the switch is on. The messages in memory are
// not changed.
func storedMessages(userID int64, messages []globals.Message) []globals.Message {
	if userID <= 0 || !MediaFilesEnabled() {
		return messages
	}
	var out []globals.Message
	budget := int64(-1)
	for i, m := range messages {
		if len(m.Content) < mediaMinBytes || !strings.Contains(m.Content, "data:image/") {
			continue
		}
		if budget < 0 {
			budget = maxStoredMediaBytes - mediaDirBytes(userID)
		}
		content, moved := storeMediaText(userID, m.Content, &budget)
		if moved == 0 {
			continue
		}
		if out == nil {
			out = make([]globals.Message, len(messages))
			copy(out, messages)
		}
		out[i].Content = content
	}
	if out == nil {
		return messages
	}
	return out
}

// loadMediaText puts the pictures back in place of their references. A
// missing file leaves the reference (shown as a broken picture).
func loadMediaText(userID int64, text string) string {
	if !strings.Contains(text, mediaRefPrefix) {
		return text
	}
	return mediaRefPattern.ReplaceAllStringFunc(text, func(ref string) string {
		parts := mediaRefPattern.FindStringSubmatch(ref)
		kind, hash := parts[1], parts[2]
		ext := mediaExt(kind)
		if ext == "" {
			return ref
		}
		data, err := os.ReadFile(mediaFile(userID, hash, ext))
		if err != nil {
			globals.Warn(fmt.Sprintf("[media] picture %s of user %d is missing", hash, userID))
			return ref
		}
		return "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
	})
}

func loadMediaMessages(userID int64, messages []globals.Message) {
	for i := range messages {
		messages[i].Content = loadMediaText(userID, messages[i].Content)
	}
}

// mediaRefs lists the picture files a stored conversation text points at.
func mediaRefs(data string) map[string]string {
	refs := map[string]string{}
	for _, m := range mediaRefPattern.FindAllStringSubmatch(data, -1) {
		if ext := mediaExt(m[1]); ext != "" {
			refs[m[2]] = ext
		}
	}
	return refs
}

// removeUnusedMedia deletes the picture files of a deleted conversation that
// no other conversation of the account uses.
func removeUnusedMedia(db *sql.DB, userID int64, refs map[string]string) {
	checked := 0
	for hash, ext := range refs {
		if checked >= 256 {
			break
		}
		checked++
		var n int
		if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM conversation WHERE user_id = ? AND data LIKE ?`,
			userID, "%"+mediaRefPrefix+"%"+hash+"%").Scan(&n); err != nil || n > 0 {
			continue
		}
		_ = os.Remove(mediaFile(userID, hash, ext))
	}
}

// RemoveAllMedia deletes every picture file of an account (all
// conversations cleared, or the account deleted).
func RemoveAllMedia(userID int64) {
	if userID > 0 {
		_ = os.RemoveAll(mediaDir(userID))
	}
}
