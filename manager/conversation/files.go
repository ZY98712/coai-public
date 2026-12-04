package conversation

import (
	"bytes"
	"chat/globals"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// PDFs sent as original files (19.60, decided by the site owner): they used
// to be kept only while the page was open, so after a reload or a
// reconnect the AI no longer saw them. Now each is stored once per account
// under storage/files/<user>/<sha256>.pdf, the message keeps a reference
// (name and hash), and the file is read back when the conversation is used
// again. Deleted with the conversation that uses it, or with the account.

var fileHash = regexp.MustCompile(`^[0-9a-f]{64}$`)

func filesDir(userID int64) string {
	return filepath.Join("storage", "files", strconv.FormatInt(userID, 10))
}

func filePath(userID int64, hash string) string {
	return filepath.Join(filesDir(userID), hash+".pdf")
}

// maxStoredFilesBytes: the PDFs one account may keep (19.71: there was no
// limit, and files were stored even when the turn was then refused).
const maxStoredFilesBytes = 1 << 30

// maxFileRefs / maxLoadedFilesBytes bound what one conversation reads back
// and what deleting it checks (19.71: references could be injected through
// presets and shared conversations, and each one cost a database scan).
const (
	maxFileRefs         = 64
	maxLoadedFilesBytes = 64 << 20
)

func storedBytes(userID int64) int64 {
	var total int64
	entries, _ := os.ReadDir(filesDir(userID))
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			total += info.Size()
		}
	}
	return total
}

// storeFiles writes the PDFs of a message and returns their references.
// Anonymous conversations (no account) keep them in memory only.
func storeFiles(userID int64, files []globals.FileContent) []globals.FileRef {
	if userID <= 0 || len(files) == 0 {
		return nil
	}
	refs := make([]globals.FileRef, 0, len(files))
	used := storedBytes(userID)
	for _, f := range files {
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil || !bytes.HasPrefix(data, []byte("%PDF")) {
			continue // only real PDFs (19.71)
		}
		sum := sha256.Sum256(data)
		hash := hex.EncodeToString(sum[:])
		path := filePath(userID, hash)
		if _, err := os.Stat(path); err != nil {
			if used+int64(len(data)) > maxStoredFilesBytes {
				globals.Warn(fmt.Sprintf("[files] user %d keeps %d MB of pdfs already: not stored", userID, used>>20))
				continue
			}
			used += int64(len(data))
			if err := os.MkdirAll(filesDir(userID), 0o755); err != nil {
				globals.Warn(fmt.Sprintf("[files] cannot store a pdf of user %d: %s", userID, err.Error()))
				continue
			}
			if err := os.WriteFile(path, data, 0o644); err != nil {
				globals.Warn(fmt.Sprintf("[files] cannot store a pdf of user %d: %s", userID, err.Error()))
				continue
			}
		}
		refs = append(refs, globals.FileRef{Name: f.Filename, Hash: hash, Size: len(data)})
	}
	return refs
}

// loadFiles reads back the PDFs of messages that have references but no
// data (a conversation loaded from the database). A missing file is
// skipped (and logged).
func (c *Conversation) loadFiles() {
	if c.UserID <= 0 {
		return
	}
	// newest messages first, at most maxLoadedFilesBytes and maxFileRefs
	loaded, refs := 0, 0
	for i := len(c.Message) - 1; i >= 0; i-- {
		m := &c.Message[i]
		if len(m.FileRefs) == 0 || len(m.Files) > 0 {
			continue
		}
		for _, ref := range m.FileRefs {
			if !fileHash.MatchString(ref.Hash) {
				continue
			}
			if refs++; refs > maxFileRefs || loaded+ref.Size > maxLoadedFilesBytes {
				return
			}
			data, err := os.ReadFile(filePath(c.UserID, ref.Hash))
			if err != nil {
				globals.Warn(fmt.Sprintf("[files] pdf %s of user %d is gone: %s", ref.Hash[:12], c.UserID, err.Error()))
				continue
			}
			loaded += len(data)
			m.Files = append(m.Files, globals.FileContent{
				Filename:  ref.Name,
				MediaType: "application/pdf",
				Data:      base64.StdEncoding.EncodeToString(data),
			})
		}
	}
}

// removeFiles deletes the stored PDFs of the given references that no other
// conversation of the account still uses.
func removeFiles(db *sql.DB, userID int64, refs []globals.FileRef) {
	seen := map[string]bool{}
	for _, ref := range refs {
		if !fileHash.MatchString(ref.Hash) || seen[ref.Hash] || len(seen) >= maxFileRefs {
			continue // each file once, a bounded number (19.71)
		}
		seen[ref.Hash] = true
		var n int
		if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM conversation WHERE user_id = ? AND data LIKE ?`,
			userID, "%"+ref.Hash+"%").Scan(&n); err != nil || n > 0 {
			continue
		}
		_ = os.Remove(filePath(userID, ref.Hash))
	}
}

// RemoveAllFiles deletes every stored PDF of an account (all conversations
// cleared, or the account deleted).
func RemoveAllFiles(userID int64) {
	if userID > 0 {
		_ = os.RemoveAll(filesDir(userID))
	}
}

func messageRefs(messages []globals.Message) []globals.FileRef {
	var refs []globals.FileRef
	for _, m := range messages {
		refs = append(refs, m.FileRefs...)
	}
	return refs
}

// withoutFiles copies messages without their files: messages from someone
// else's shared conversation or from a preset never point at files of this
// account (19.71).
func withoutFiles(messages []globals.Message) []globals.Message {
	out := make([]globals.Message, len(messages))
	for i, m := range messages {
		m.Files, m.FileRefs = nil, nil
		out[i] = m
	}
	return out
}
