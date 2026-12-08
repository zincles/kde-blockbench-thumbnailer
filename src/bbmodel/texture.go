package bbmodel

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type texture struct {
	ID           string  `json:"uuid"`
	Source       string  `json:"source"`
	Path         string  `json:"path"`
	RelativePath string  `json:"relative_path"`
	Width        float64 `json:"uv_width"`
	Height       float64 `json:"uv_height"`
	Default      bool    `json:"use_as_default"`
	Wrap         string  `json:"wrap_mode"`
}

func (m *model) textureIndex(ref, inherited json.RawMessage) int {
	if len(ref) == 0 || string(ref) == "false" {
		ref = inherited
	}
	if len(ref) > 0 && string(ref) != "false" {
		if ref[0] == '"' {
			var id string
			if json.Unmarshal(ref, &id) == nil {
				for i, tex := range m.Textures {
					if tex.ID == id {
						return i
					}
				}
			}
		} else if i, err := strconv.Atoi(string(ref)); err == nil && i >= 0 && i < len(m.Textures) {
			return i
		}
		return -1
	}
	switch m.Meta.Format {
	case "bedrock", "bedrock_old", "bedrock_block", "modded_entity", "skin", "optifine_entity", "optifine_part":
		for i, tex := range m.Textures {
			if tex.Default {
				return i
			}
		}
		if len(m.Textures) > 0 {
			return 0
		}
	}
	return -1
}

func (m *model) uvSize(index int) (width, height float64) {
	width, height = m.Resolution.Width, m.Resolution.Height
	if index >= 0 {
		t := m.Textures[index]
		switch m.Meta.Format {
		case "bedrock", "bedrock_old", "bedrock_block", "java_block", "modded_entity", "skin":
		default:
			if t.Width > 0 {
				width = t.Width
			}
			if t.Height > 0 {
				height = t.Height
			}
		}
	}
	if width <= 0 {
		width = 16
	}
	if height <= 0 {
		height = 16
	}
	return width, height
}

func (m *model) normalizedUV(p uv, index int) uv {
	w, h := m.uvSize(index)
	return uv{p[0] / w, p[1] / h}
}

type bitmap struct {
	pixels      *image.NRGBA
	frameHeight int
	repeat      bool
	translucent bool
}

func (m *model) loadTextures(triangles []triangle, modelPath string) ([]bitmap, error) {
	textures := make([]bitmap, len(m.Textures))
	seen := make([]bool, len(m.Textures))
	remaining := int64(16 << 20)
	for _, t := range triangles {
		i := t.texture
		if i < 0 || seen[i] {
			continue
		}
		seen[i] = true
		tex := m.Textures[i]
		pixels, err := m.texturePixels(tex, modelPath, &remaining)
		if err != nil {
			return nil, fmt.Errorf("read texture %d: %w", i, err)
		}
		if pixels == nil {
			continue
		}
		width, height := pixels.Bounds().Dx(), pixels.Bounds().Dy()
		b := bitmap{pixels: pixels, frameHeight: height, repeat: tex.Wrap == "repeat"}
		w, h := m.uvSize(i)
		if m.Meta.Format != "bedrock_old" && m.Meta.Format != "modded_entity" && m.Meta.Format != "skin" {
			frames := float64(height) * w / (float64(width) * h)
			if n := math.Round(frames); n > 1 && n <= float64(height) && math.Abs(n-frames) < 0.01 && height%int(n) == 0 {
				b.frameHeight /= int(n)
			}
		}
		for y := range b.frameHeight {
			for x := range width {
				a := pixels.Pix[y*pixels.Stride+x*4+3]
				if a > 0 && a < 255 {
					b.translucent = true
					break
				}
			}
			if b.translucent {
				break
			}
		}
		textures[i] = b
	}
	return textures, nil
}

func (m *model) texturePixels(tex texture, modelPath string, remaining *int64) (*image.NRGBA, error) {
	prefix, encoded, embedded := strings.Cut(tex.Source, ",")
	if embedded && (prefix == "data:image/png;base64" || prefix == "data:image/jpeg;base64") {
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, err
		}
		return decodeTexture(bytes.NewReader(data), remaining)
	}
	if modelPath == "" {
		return nil, nil
	}
	dir := filepath.Dir(modelPath)
	if relative := localPath(tex.RelativePath); relative != "" && !filepath.IsAbs(relative) {
		// Before 4.10 paths were saved relative to the model file as a directory.
		if m.version[0] < 4 || m.version[0] == 4 && m.version[1] < 10 {
			if pixels := readTextureFile(filepath.Join(modelPath, relative), remaining); pixels != nil {
				return pixels, nil
			}
		}
		if pixels := readTextureFile(filepath.Join(dir, relative), remaining); pixels != nil {
			return pixels, nil
		}
	}
	if path := localPath(tex.Path); path != "" {
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		return readTextureFile(path, remaining), nil
	}
	return nil, nil
}

func localPath(path string) string {
	path = strings.ReplaceAll(path, `\`, "/")
	first, _, _ := strings.Cut(path, "/")
	if strings.HasPrefix(path, "//") || strings.Contains(first, ":") {
		return ""
	}
	return path
}

const maxTextureBytes = 64 << 20

func readTextureFile(path string, remaining *int64) *image.NRGBA {
	// Opening a FIFO must not block a preview worker before Stat can reject it.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxTextureBytes {
		return nil
	}
	pixels, err := decodeTexture(f, remaining)
	if err != nil {
		return nil
	}
	return pixels
}

func decodeTexture(r io.ReadSeeker, remaining *int64) (*image.NRGBA, error) {
	cfg, _, err := image.DecodeConfig(io.LimitReader(r, maxTextureBytes))
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, fmt.Errorf("texture dimensions exceed limits")
	}
	count := int64(cfg.Width) * int64(cfg.Height)
	if count > *remaining {
		return nil, fmt.Errorf("decoded textures exceed pixel budget")
	}
	*remaining -= count
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(io.LimitReader(r, maxTextureBytes))
	if err != nil {
		return nil, err
	}
	if pixels, ok := decoded.(*image.NRGBA); ok {
		return pixels, nil
	}
	pixels := image.NewNRGBA(decoded.Bounds())
	draw.Draw(pixels, pixels.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	return pixels, nil
}
