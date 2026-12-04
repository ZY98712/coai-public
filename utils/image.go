package utils

import (
	"bytes"
	"chat/globals"
	"fmt"
	"image"
	_ "image/gif" // registers the decoders used by image.DecodeConfig
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"os"
	"path"
	"strings"

	_ "github.com/chai2010/webp"
)

type Image struct {
	// Width and Height are read from the image header only (19.69): fully
	// decoding a picture just to know its size let a small, highly
	// compressed PNG (40000x40000 pixels in a few MB) make the server
	// allocate gigabytes.
	Width   int
	Height  int
	Content string
}

type Images []Image

// maxImagePixels: a picture with more pixels is refused before anything
// else reads it (no provider accepts one this large anyway).
const maxImagePixels = 100_000_000

// imageSize reads the dimensions from the header of an encoded picture.
func imageSize(raw []byte) (int, int, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, err
	}
	if config.Width <= 0 || config.Height <= 0 {
		return 0, 0, fmt.Errorf("invalid image size")
	}
	if int64(config.Width)*int64(config.Height) > maxImagePixels {
		return 0, 0, fmt.Errorf("image too large: %dx%d", config.Width, config.Height)
	}
	return config.Width, config.Height, nil
}

func NewImage(url string) (*Image, error) {
	if strings.HasPrefix(url, "data:image/") {
		data := SafeSplit(url, ",", 2)
		if data[1] == "" {
			return nil, nil
		}

		decoded, err := Base64Decode(data[1])
		if err != nil {
			return nil, err
		}

		width, height, err := imageSize(decoded)
		if err != nil {
			return nil, err
		}

		return &Image{
			Width:   width,
			Height:  height,
			Content: url,
		}, nil
	}

	switch suffix := strings.ToLower(path.Ext(url)); suffix {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif":
	default:
		return nil, fmt.Errorf("unsupported image format: %s", suffix)
	}

	raw, _, err := FetchImage(url)
	if err != nil {
		return nil, err
	}

	width, height, err := imageSize(raw)
	if err != nil {
		return nil, err
	}

	return &Image{
		Width:   width,
		Height:  height,
		Content: url,
	}, nil
}

func NewImageContent(content string) *Image {
	return &Image{
		Content: content,
	}
}

func ConvertToBase64(url string) (string, error) {
	if strings.HasPrefix(url, "data:image/") {
		data := strings.SplitN(url, ",", 2)
		if len(data) != 2 {
			return "", nil
		}

		return data[1], nil
	}

	data, _, err := FetchImage(url)
	if err != nil {
		return "", err
	}

	return Base64EncodeBytes(data), nil
}

func (i *Image) GetWidth() int {
	if i == nil {
		return 0
	}
	return i.Width
}

func (i *Image) GetHeight() int {
	if i == nil {
		return 0
	}
	return i.Height
}

func (i *Image) CountTokens(model string) int {
	if i == nil || i.Width <= 0 || i.Height <= 0 {
		return 0
	}

	if globals.IsVisionModel(model) {
		// Tile size is 512x512.
		// Images larger than 2048x2048 are limited to 16 tiles.
		x := LimitMax(
			math.Ceil(float64(i.GetWidth())/512),
			4,
		)
		y := LimitMax(
			math.Ceil(float64(i.GetHeight())/512),
			4,
		)

		tiles := int(x) * int(y)
		return 85 + 170*tiles
	}

	return 0
}

func (i *Image) IsBase64() bool {
	return i != nil &&
		strings.HasPrefix(i.Content, "data:image/")
}

func (i *Image) GetType() string {
	if i == nil {
		return ""
	}

	// Examples: image/jpeg, image/png, image/gif.
	if i.IsBase64() {
		t := SafeSplit(i.Content, ";", 2)[0]
		return strings.ReplaceAll(t, "data:", "")
	}

	switch strings.ToLower(path.Ext(i.Content)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"

	case ".png":
		return "image/png"

	case ".gif":
		return "image/gif"

	case ".webp":
		return "image/webp"

	case ".bmp":
		return "image/bmp"

	default:
		return ""
	}
}

func (i *Image) ToBase64() string {
	if i == nil {
		return ""
	}

	if i.IsBase64() {
		return i.Content
	}

	data, err := ConvertToBase64(i.Content)
	if err != nil {
		globals.Warn(
			fmt.Sprintf(
				"cannot convert image to base64: %s",
				err.Error(),
			),
		)
		return ""
	}

	return fmt.Sprintf(
		"data:%s;base64,%s",
		i.GetType(),
		data,
	)
}

func (i *Image) ToRawBase64() string {
	if i == nil {
		return ""
	}

	if i.IsBase64() {
		return SafeSplit(i.Content, ",", 2)[1]
	}

	data, err := ConvertToBase64(i.Content)
	if err != nil {
		globals.Warn(
			fmt.Sprintf(
				"cannot convert image to base64: %s",
				err.Error(),
			),
		)
		return ""
	}

	return data
}

// storedImageExt: the picture types kept under /attachments, by the type
// the bytes really are (19.101). SVG can carry script and is not kept.
var storedImageExt = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// DownloadImage saves a picture from a public link (19.101: the link an
// image API answered with was fetched with a plain http.Get, no size or time
// limit and no check of the address, so it could reach the server's own
// network, and whatever came back was kept and served from this site).
func DownloadImage(url string, filePath string) error {
	data, _, err := FetchImage(url)
	if err != nil {
		return err
	}
	if storedImageExt[http.DetectContentType(data)] == "" {
		return fmt.Errorf("not a png, jpeg, webp or gif picture")
	}
	return os.WriteFile(filePath, data, 0644)
}

func StoreImage(url string) string {
	if !globals.AcceptImageStore {
		return url
	}

	data, _, err := FetchImage(url)
	if err != nil {
		globals.Warn(fmt.Sprintf("[utils] save image error: %s", err.Error()))
		return url
	}
	ext := storedImageExt[http.DetectContentType(data)]
	if ext == "" {
		globals.Warn("[utils] save image error: not a png, jpeg, webp or gif picture")
		return url
	}

	hash := Md5Encrypt(url) + ext
	filePath := fmt.Sprintf("storage/attachments/%s", hash)
	if err := os.WriteFile(filePath, data, 0644); err != nil {
		globals.Warn(fmt.Sprintf("[utils] save image error: %s", err.Error()))
		return url
	}

	return fmt.Sprintf(
		"%s/attachments/%s",
		globals.NotifyUrl,
		hash,
	)
}
