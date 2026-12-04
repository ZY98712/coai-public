package admin

import (
	"chat/globals"
	"chat/utils"
	"fmt"
	"github.com/gin-gonic/gin"
	"path/filepath"
	"strings"
)

type LogFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

func ListLogs() []LogFile {
	return utils.Each(utils.Walk("logs"), func(path string) LogFile {
		return LogFile{
			Path: strings.TrimLeft(path, "logs/"),
			Size: utils.GetFileSize(path),
		}
	})
}

// getLogPath keeps a requested log file inside logs/ (19.70): the name was
// joined as-is, so "../config/config.yaml" read (or deleted) any file the
// server can reach, including the secret that signs login tokens.
func getLogPath(path string) string {
	rel := strings.TrimPrefix(filepath.Clean("/"+path), "/")
	if rel == "" || rel == "." {
		rel = "-" // no such file
	}
	return filepath.Join("logs", rel)
}

func getBlobFile(c *gin.Context, path string) {
	c.File(getLogPath(path))
}

func deleteLogFile(path string) error {
	return utils.DeleteFile(getLogPath(path))
}

func getLatestLogs(n int) string {
	if n <= 0 {
		n = 100
	}

	content, err := utils.ReadFileLatestLines(getLogPath(globals.DefaultLoggerFile), n)

	if err != nil {
		return fmt.Sprintf("read error: %s", err.Error())
	}

	return content
}
