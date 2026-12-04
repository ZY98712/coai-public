package utils

import (
	"chat/globals"
	"encoding/json"
	"fmt"
	"html"
	"mime"
	"os"
	"strings"
	"sync"

	"github.com/gin-contrib/static"
	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

var configFile = "config/config.yaml"
var configTmpFile = "config/config.tmp.yaml"
var configBackupFile = "config/config.bak.yaml"
var configExampleFile = "config.example.yaml"
var configMutex sync.Mutex

var redirectRoutes = []string{
	"/v1",
	"/v1beta", // Gemini API format (19.108)
	"/mj",
	"/attachments",
}

func SaveConfig(key string, value interface{}) error {
	// save config to file with mutex lock
	configMutex.Lock()
	defer configMutex.Unlock()

	// the file is merged in a viper of its own, and the global one (read by
	// every request) gets a single Set at the end (19.71: reading the file
	// into it and setting every key while requests read it could crash the
	// process with "concurrent map read and map write"). Environment values
	// are no longer copied into the file either.
	v := viper.New()
	v.SetConfigFile(configFile)
	if err := v.ReadInConfig(); err != nil {
		return err
	}
	if err := v.WriteConfigAs(configBackupFile); err != nil {
		return err
	}
	v.Set(key, value)
	if err := v.WriteConfigAs(configTmpFile); err != nil {
		return err
	}

	if _, err := os.Stat(configFile); err == nil {
		if removeErr := os.Remove(configFile); removeErr != nil {
			return removeErr
		}
	}

	if err := os.Rename(configTmpFile, configFile); err != nil {
		return err
	}

	viper.Set(key, value)
	return nil
}

func ApplySeo(title, icon string) {
	// seo optimization

	if !viper.GetBool("serve_static") {
		return
	}

	content, err := ReadFile("./app/dist/index.html")
	if err != nil {
		globals.Warn(fmt.Sprintf("[service] failed to read index.html: %s", err.Error()))
		return
	}

	// escaped (19.101: the site name and logo went into the page as they were
	// typed, so markup in them became part of every page)
	if len(title) > 0 {
		content = strings.ReplaceAll(content, "CoAI.Dev", html.EscapeString(title))
		content = strings.ReplaceAll(content, "chatnio", html.EscapeString(strings.ToLower(title)))
	}

	if len(icon) > 0 {
		content = strings.ReplaceAll(content, "/favicon.ico", html.EscapeString(icon))
	}

	if err := WriteFile("./app/dist/index.cache.html", content, true); err != nil {
		globals.Warn(fmt.Sprintf("[service] failed to write index.cache.html: %s", err.Error()))
	}

	globals.Info("[service] seo optimization applied to index.cache.html")
}

func ApplyPWAManifest(content string) {
	// pwa manifest rewrite (site.webmanifest -> site.cache.webmanifest)

	if !viper.GetBool("serve_static") {
		return
	}

	if len(content) == 0 {
		// read from site.webmanifest if not provided

		var err error
		content, err = ReadFile("./app/dist/site.webmanifest")
		if err != nil {
			globals.Warn(fmt.Sprintf("[service] failed to read site.webmanifest: %s", err.Error()))
			return
		}
	}

	content = manifestWithTitle(content, viper.GetString("system.general.title"))
	if err := WriteFile("./app/dist/site.cache.webmanifest", content, true); err != nil {
		globals.Warn(fmt.Sprintf("[service] failed to write site.cache.webmanifest: %s", err.Error()))
	}

	globals.Info("[service] pwa manifest applied to site.cache.webmanifest")
}

// manifestWithTitle names the installed app after the site (the default
// manifest says "CoAI", whatever the site is called). A manifest the admin
// wrote is left as it is when it already has its own name.
func manifestWithTitle(content, title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return content
	}
	var manifest map[string]interface{}
	if json.Unmarshal([]byte(content), &manifest) != nil {
		return content
	}
	changed := false
	for _, key := range []string{"name", "short_name"} {
		if v, _ := manifest[key].(string); v == "" || v == "CoAI" || v == "Chat Nio" {
			manifest[key] = title
			changed = true
		}
	}
	if !changed {
		return content
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return content
	}
	return string(data)
}

func ReadPWAManifest() (content string) {
	// read site.cache.webmanifest content or site.webmanifest if not found

	if !viper.GetBool("serve_static") {
		return
	}

	if text, err := ReadFile("./app/dist/site.cache.webmanifest"); err == nil && len(text) > 0 {
		return text
	}

	if text, err := ReadFile("./app/dist/site.webmanifest"); err != nil {
		globals.Warn(fmt.Sprintf("[service] failed to read site.webmanifest: %s", err.Error()))
	} else {
		content = text
	}

	return
}

func RegisterStaticRoute(engine *gin.Engine) {
	// static files are in ~/app/dist

	if !viper.GetBool("serve_static") {
		engine.NoRoute(func(c *gin.Context) {
			c.JSON(404, gin.H{"status": false, "message": "not found or method not allowed"})
		})
		return
	}

	if !IsFileExist("./app/dist") {
		fmt.Println("[service] app/dist not found, please run `npm run build`")
		return
	}

	ApplySeo(viper.GetString("system.general.title"), viper.GetString("system.general.logo"))
	ApplyPWAManifest(viper.GetString("system.general.pwamanifest"))

	engine.GET("/", func(c *gin.Context) {
		c.Header("Cache-Control", "no-cache")
		SetPageSecurityHeaders(c)
		c.File("./app/dist/index.cache.html")
	})

	engine.GET("/site.webmanifest", func(c *gin.Context) {
		c.File("./app/dist/site.cache.webmanifest")
	})

	// app installers (download page): the right types, saved as files
	_ = mime.AddExtensionType(".apk", "application/vnd.android.package-archive")
	_ = mime.AddExtensionType(".exe", "application/vnd.microsoft.portable-executable")
	// one-click installers (coai.sh, coai.ps1, 19.110): text in UTF-8, so
	// Windows PowerShell 5.1's irm decodes the Chinese messages right
	_ = mime.AddExtensionType(".sh", "text/plain; charset=utf-8")
	_ = mime.AddExtensionType(".ps1", "text/plain; charset=utf-8")
	engine.Use(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/download/") {
			c.Header("Content-Disposition", "attachment")
		}
		// the page itself is checked every time (it names the current
		// files); the files under /assets have their content hash in the
		// name and never change
		SetPageSecurityHeaders(c) // pages only (19.77)
		switch {
		case strings.HasPrefix(path, "/assets/"):
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		case path == "/" || strings.HasSuffix(path, ".html") || strings.HasSuffix(path, ".sh") || strings.HasSuffix(path, ".ps1") || !strings.Contains(path[strings.LastIndex(path, "/")+1:], "."):
			if !strings.HasPrefix(path, "/api/") {
				c.Header("Cache-Control", "no-cache")
			}
		}
		c.Next()
	})
	// no folder listings (19.101: /assets/ and /download/ listed every file)
	engine.Use(static.Serve("/", static.LocalFile("./app/dist", false)))
	engine.NoRoute(staticNoRoute)

	for _, route := range redirectRoutes {
		engine.Any(fmt.Sprintf("%s/*path", route), func(c *gin.Context) {
			c.Request.URL.Path = "/api" + c.Request.URL.Path
			fmt.Println(c.Request.URL.Path)
			engine.HandleContext(c)
		})
	}

	fmt.Println(`[service] start serving static files from ~/app/dist`)
}
