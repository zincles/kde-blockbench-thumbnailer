package bbmodel

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"sort"
)

const MaxThumbnailSize = 1024

// Render decodes a project and renders its default pose into a transparent square.
func Render(r io.Reader, size int) (*image.NRGBA, error) {
	return RenderWithLocalTextures(r, "", size)
}

// RenderWithLocalTextures also resolves local PNG and JPEG references using
// modelPath as the original path of the BBModel document.
func RenderWithLocalTextures(r io.Reader, modelPath string, size int) (*image.NRGBA, error) {
	if size < 1 || size > MaxThumbnailSize {
		return nil, fmt.Errorf("thumbnail size must be between 1 and %d", MaxThumbnailSize)
	}
	m, err := readModel(r)
	if err != nil {
		return nil, err
	}
	triangles, err := m.triangles()
	if err != nil {
		return nil, err
	}
	textures, err := m.loadTextures(triangles, modelPath)
	if err != nil {
		return nil, err
	}
	return render(triangles, textures, size)
}

type screenTriangle struct {
	positions [3]vec3
	uvs       [3]uv
	texture   int
	light     float64
}

func (t screenTriangle) depth() float64 {
	return (t.positions[0][2] + t.positions[1][2] + t.positions[2][2]) / 3
}

func render(triangles []triangle, textures []bitmap, size int) (*image.NRGBA, error) {
	// Default Blockbench front is -Z. This view is 45 degrees off-axis and 30 above.
	view := vec3{-math.Sqrt(3.0 / 8), 0.5, -math.Sqrt(3.0 / 8)}
	right := vec3{0, 1, 0}.cross(view).normalized()
	up := view.cross(right)
	light := vec3{-0.4, 0.85, -0.33}.normalized()
	origin := triangles[0].vertices[0].position
	loX, loY, hiX, hiY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	projected := make([]screenTriangle, 0, len(triangles))
	for _, tri := range triangles {
		p := tri.vertices
		normal := p[1].position.sub(p[0].position).cross(p[2].position.sub(p[0].position)).normalized()
		if normal == (vec3{}) {
			continue
		}
		if normal.dot(view) < 0 {
			if !tri.doubleSided {
				continue
			}
			normal = normal.mul(-1)
		}
		t := screenTriangle{texture: tri.texture, light: 1}
		if tri.shade {
			t.light = 0.55 + 0.45*max(0, normal.dot(light))
		}
		for i, v := range p {
			point := v.position.sub(origin)
			x, y := point.dot(right), -point.dot(up)
			t.positions[i] = vec3{x, y, point.dot(view)}
			t.uvs[i] = v.uv
			loX, loY, hiX, hiY = min(loX, x), min(loY, y), max(hiX, x), max(hiY, y)
		}
		projected = append(projected, t)
	}
	span := max(hiX-loX, hiY-loY)
	if len(projected) == 0 || span <= 0 {
		return nil, fmt.Errorf("model has no projected surface")
	}
	centerX, centerY := (loX+hiX)/2, (loY+hiY)/2
	scale := float64(size) * 0.88 / span
	center := float64(size) / 2
	for i := range projected {
		for j, p := range projected[i].positions {
			projected[i].positions[j] = vec3{(p[0]-centerX)*scale + center, (p[1]-centerY)*scale + center, p[2]}
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	depth := make([]float64, size*size)
	for i := range depth {
		depth[i] = math.Inf(-1)
	}
	remaining := int64(64 << 20)
	var translucent []int
	for i, t := range projected {
		var tex bitmap
		if t.texture >= 0 {
			tex = textures[t.texture]
		}
		if tex.translucent {
			translucent = append(translucent, i)
		}
		if !rasterize(img, depth, t, tex, false, &remaining) {
			return nil, fmt.Errorf("thumbnail exceeds rasterization budget")
		}
	}
	// Draw fractional alpha back-to-front after filling the opaque depth buffer.
	sort.SliceStable(translucent, func(i, j int) bool { return projected[translucent[i]].depth() < projected[translucent[j]].depth() })
	for _, i := range translucent {
		t := projected[i]
		if !rasterize(img, depth, t, textures[t.texture], true, &remaining) {
			return nil, fmt.Errorf("thumbnail exceeds rasterization budget")
		}
	}
	return img, nil
}

func edge(a, b vec3, x, y float64) float64 { return (b[0]-a[0])*(y-a[1]) - (b[1]-a[1])*(x-a[0]) }

// One triangle owns pixels on a shared edge, including at exact half-pixels.
func includesEdge(value float64, a, b vec3) bool {
	return value > 0 || value == 0 && (a[1] > b[1] || a[1] == b[1] && a[0] < b[0])
}

func rasterize(img *image.NRGBA, depth []float64, t screenTriangle, tex bitmap, translucent bool, budget *int64) bool {
	a, b, c := t.positions[0], t.positions[1], t.positions[2]
	area := edge(a, b, c[0], c[1])
	if math.Abs(area) < 1e-10 {
		return true
	}
	if area < 0 {
		b, c = c, b
		t.uvs[1], t.uvs[2] = t.uvs[2], t.uvs[1]
		area = -area
	}
	width := img.Rect.Dx()
	x0 := max(0, int(math.Floor(min(a[0], b[0], c[0]))))
	x1 := min(width, int(math.Ceil(max(a[0], b[0], c[0]))))
	y0 := max(0, int(math.Floor(min(a[1], b[1], c[1]))))
	y1 := min(img.Rect.Dy(), int(math.Ceil(max(a[1], b[1], c[1]))))
	*budget -= int64(x1-x0) * int64(y1-y0)
	if *budget < 0 {
		return false
	}
	reciprocal := 1 / area
	for y := y0; y < y1; y++ {
		py := float64(y) + 0.5
		for x := x0; x < x1; x++ {
			px := float64(x) + 0.5
			e0, e1, e2 := edge(b, c, px, py), edge(c, a, px, py), edge(a, b, px, py)
			if !includesEdge(e0, b, c) || !includesEdge(e1, c, a) || !includesEdge(e2, a, b) {
				continue
			}
			w0, w1, w2 := e0*reciprocal, e1*reciprocal, e2*reciprocal
			z := w0*a[2] + w1*b[2] + w2*c[2]
			index := y*width + x
			if z <= depth[index] {
				continue
			}
			pixel := color.NRGBA{R: 192, G: 192, B: 192, A: 255}
			if tex.pixels != nil {
				u := w0*t.uvs[0][0] + w1*t.uvs[1][0] + w2*t.uvs[2][0]
				v := w0*t.uvs[0][1] + w1*t.uvs[1][1] + w2*t.uvs[2][1]
				pixel = tex.sample(u, v)
			}
			if pixel.A == 0 || (pixel.A < 255) != translucent {
				continue
			}
			pixel.R = byte(float64(pixel.R)*t.light + 0.5)
			pixel.G = byte(float64(pixel.G)*t.light + 0.5)
			pixel.B = byte(float64(pixel.B)*t.light + 0.5)
			if translucent {
				pixel = over(pixel, img.NRGBAAt(x, y))
			} else {
				depth[index] = z
			}
			img.SetNRGBA(x, y, pixel)
		}
	}
	return true
}

func (t bitmap) sample(u, v float64) color.NRGBA {
	if t.repeat {
		u -= math.Floor(u)
		v -= math.Floor(v)
	}
	bounds := t.pixels.Bounds()
	x := int(min(1, max(0, u)) * float64(bounds.Dx()))
	y := int(min(1, max(0, v)) * float64(t.frameHeight))
	return t.pixels.NRGBAAt(bounds.Min.X+min(x, bounds.Dx()-1), bounds.Min.Y+min(y, t.frameHeight-1))
}

func over(front, back color.NRGBA) color.NRGBA {
	a := int(front.A) * 255
	b := int(back.A) * (255 - int(front.A))
	total := a + b
	mix := func(f, g byte) byte { return byte((int(f)*a + int(g)*b + total/2) / total) }
	return color.NRGBA{R: mix(front.R, back.R), G: mix(front.G, back.G), B: mix(front.B, back.B), A: byte((total + 127) / 255)}
}
