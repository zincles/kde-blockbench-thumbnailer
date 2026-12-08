package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestLinkedTextures(t *testing.T) {
	root := t.TempDir()
	modelDir := filepath.Join(root, "models")
	textureDir := filepath.Join(root, "textures")
	for _, dir := range []string{modelDir, textureDir} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	red := color.NRGBA{R: 255, A: 255}
	blue := color.NRGBA{B: 255, A: 255}
	pixels := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	var encoded bytes.Buffer
	writeTexture := func(name string, pixel color.NRGBA) []byte {
		t.Helper()
		pixels.SetNRGBA(0, 0, pixel)
		encoded.Reset()
		if err := png.Encode(&encoded, pixels); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(textureDir, name), encoded.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return encoded.Bytes()
	}
	writeTexture("red texture.png", red)
	bluePath := filepath.Join(textureDir, "blue.png")
	embeddedBlue := "data:image/png;base64," + base64.StdEncoding.EncodeToString(writeTexture("blue.png", blue))
	badPath := filepath.Join(textureDir, "broken.png")
	if err := os.WriteFile(badPath, []byte("invalid PNG"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, version string
		texture       map[string]string
		want          color.NRGBA
	}{
		{"relative beside model", "5.0", map[string]string{"relative_path": "../textures/red texture.png", "path": bluePath}, red},
		{"legacy relative path", "4.0", map[string]string{"relative_path": `..\..\textures\red texture.png`, "path": bluePath}, red},
		{"absolute fallback", "4.10", map[string]string{"relative_path": "missing.png", "path": bluePath}, blue},
		{"corrupt relative fallback", "5.0", map[string]string{"relative_path": "../textures/broken.png", "path": bluePath}, blue},
		{"embedded wins", "5.0", map[string]string{"source": embeddedBlue, "relative_path": "../textures/red texture.png"}, blue},
		{"missing or remote asset", "5.0", map[string]string{"relative_path": "missing.png", "path": "https://example.invalid/texture.png"}, color.NRGBA{R: 192, G: 192, B: 192, A: 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			texture, err := json.Marshal(tc.texture)
			if err != nil {
				t.Fatal(err)
			}
			model := fmt.Sprintf(`{"meta":{"format_version":%q,"model_format":"free"},"elements":[{"from":[0,0,0],"to":[16,16,16],"shade":false,"faces":{"north":{"texture":0,"uv":[0,0,16,16]}}}],"textures":[%s]}`, tc.version, texture)
			input := filepath.Join(modelDir, "example.bbmodel")
			output := filepath.Join(root, "preview.png")
			if err := os.WriteFile(input, []byte(model), 0600); err != nil {
				t.Fatal(err)
			}
			if err := run([]string{input, output, "64"}); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if got := color.NRGBAModel.Convert(img.At(32, 32)); got != tc.want {
				t.Errorf("center pixel = %v, want %v", got, tc.want)
			}
		})
	}
}
