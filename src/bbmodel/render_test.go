package bbmodel

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"
)

func TestOutlinerVersions(t *testing.T) {
	old := `"outliner":[{"uuid":"outer","origin":[1,0,0],"rotation":[0,0,90],"children":[{"uuid":"inner","origin":[2,0,0],"rotation":[0,90,0],"children":["cube"]},{"uuid":"hidden","visibility":false,"children":["hidden-cube"]}]}]`
	modern := `"groups":[{"uuid":"outer","origin":[1,0,0],"rotation":[0,0,90]},{"uuid":"inner","origin":[2,0,0],"rotation":[0,90,0]},{"uuid":"hidden","visibility":false}],"outliner":[{"uuid":"outer","children":[{"uuid":"inner","children":["cube"]},{"uuid":"hidden","children":["hidden-cube"]}]}]`
	for _, tc := range []struct{ version, layout string }{{"4.0", old}, {"5.0", modern}} {
		t.Run(tc.version, func(t *testing.T) {
			input := fmt.Sprintf(`{"meta":{"format_version":%q,"model_format":"free"},"elements":[{"uuid":"cube","from":[2,0,0],"to":[3,1,1],"origin":[2,0,0],"rotation":[90,0,0],"faces":{"south":{}}},{"uuid":"hidden-cube","from":[100,100,100],"to":[200,200,200]}],%s}`, tc.version, tc.layout)
			m, err := readModel(strings.NewReader(input))
			if err != nil {
				t.Fatal(err)
			}
			tris, err := m.triangles()
			if err != nil {
				t.Fatal(err)
			}
			if len(tris) != 2 {
				t.Fatalf("got %d triangles, want two from the visible face", len(tris))
			}
			for i, want := range []vec3{{2, 2, 0}, {2, 1, 0}, {2, 2, -1}} {
				got := tris[0].vertices[i].position
				if delta := got.sub(want); math.Sqrt(delta.dot(delta)) > 1e-10 {
					t.Errorf("vertex %d = %v, want %v", i, got, want)
				}
			}
		})
	}
}

func TestFaceUVRotation(t *testing.T) {
	input := `{"meta":{"format_version":"5.0","model_format":"free"},"resolution":{"width":16,"height":16},"textures":[{"uuid":"tex","uv_width":32,"uv_height":64}],"elements":[{"uuid":"cube","from":[0,0,0],"to":[1,1,1],"faces":{"north":{"texture":"tex","uv":[4,8,12,24],"rotation":90},"south":{"texture":null},"up":{"enabled":false}}}]}`
	m, err := readModel(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	tris, err := m.triangles()
	if err != nil {
		t.Fatal(err)
	}
	if len(tris) != 2 || tris[0].texture != 0 {
		t.Fatalf("expected one face with texture 0, got %v", tris)
	}
	want := [3]uv{{.125, .375}, {.375, .375}, {.125, .125}}
	for i, coord := range want {
		if got := tris[0].vertices[i].uv; got != coord {
			t.Errorf("UV %d = %v, want %v", i, got, coord)
		}
	}
}

func TestDepthCutoutAndPartialAlpha(t *testing.T) {
	red := color.NRGBA{R: 255, A: 255}
	blue := color.NRGBA{B: 255, A: 255}
	texture := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	texture.SetNRGBA(0, 0, red)
	texture.SetNRGBA(2, 0, color.NRGBA{R: 255, A: 128})
	paint := func(z float64) screenTriangle {
		return screenTriangle{positions: [3]vec3{{0, 0, z}, {8, 0, z}, {0, 8, z}}, uvs: [3]uv{{0, 0}, {1, 0}, {0, 0}}, light: 1}
	}
	back := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	back.SetNRGBA(0, 0, blue)
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	buf := make([]float64, 64)
	for i := range buf {
		buf[i] = math.Inf(-1)
	}
	budget := int64(1000)
	front := bitmap{pixels: texture, frameHeight: 1, translucent: true}
	if !rasterize(img, buf, paint(2), front, false, &budget) ||
		!rasterize(img, buf, paint(1), bitmap{pixels: back, frameHeight: 1}, false, &budget) ||
		!rasterize(img, buf, paint(2), front, true, &budget) {
		t.Fatal("raster budget exhausted")
	}
	for _, entry := range []struct {
		x    int
		want color.NRGBA
	}{{1, red}, {3, blue}, {6, color.NRGBA{R: 128, B: 127, A: 255}}} {
		if got := img.NRGBAAt(entry.x, 0); got != entry.want {
			t.Errorf("pixel %d: got %v, want %v", entry.x, got, entry.want)
		}
	}
}

func TestRenderTexturedModel(t *testing.T) {
	tex := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	want := color.NRGBA{G: 240, B: 120, A: 255}
	tex.SetNRGBA(0, 0, want)
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, tex); err != nil {
		t.Fatal(err)
	}
	input := fmt.Sprintf(`{"meta":{"format_version":"5.0","model_format":"free"},"elements":[{"uuid":"cube","from":[0,0,0],"to":[16,16,16],"shade":false,"faces":{"north":{"texture":0,"uv":[0,0,16,16]}}}],"textures":[{"source":"data:image/png;base64,%s"}]}`, base64.StdEncoding.EncodeToString(pngData.Bytes()))
	img, err := Render(strings.NewReader(input), 128)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.NRGBAAt(64, 64); got != want {
		t.Errorf("center pixel = %v, want %v", got, want)
	}
	if got := img.NRGBAAt(0, 0); got != (color.NRGBA{}) {
		t.Errorf("background pixel = %v", got)
	}
}

func TestMeshUsesLocalVertices(t *testing.T) {
	input := `{"meta":{"format_version":"5.0","model_format":"free"},"elements":[{"uuid":"mesh","type":"mesh","origin":[3,4,5],"scale":[2,1,1],"vertices":{"a":[0,0,0],"b":[1,0,0],"c":[1,1,0],"d":[0,1,0]},"faces":{"quad":{"vertices":["a","b","c","d"],"uv":{"b":[16,8]}}}}]}`
	m, err := readModel(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	tris, err := m.triangles()
	if err != nil {
		t.Fatal(err)
	}
	if len(tris) != 2 {
		t.Fatalf("got %d triangles, want 2", len(tris))
	}
	if got := tris[0].vertices[1]; got != (vertex{vec3{5, 4, 5}, uv{1, .5}}) {
		t.Errorf("transformed vertex: %v", got)
	}
}
