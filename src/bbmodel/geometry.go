package bbmodel

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
)

func (v vec3) add(w vec3) vec3    { return vec3{v[0] + w[0], v[1] + w[1], v[2] + w[2]} }
func (v vec3) sub(w vec3) vec3    { return vec3{v[0] - w[0], v[1] - w[1], v[2] - w[2]} }
func (v vec3) mul(s float64) vec3 { return vec3{v[0] * s, v[1] * s, v[2] * s} }
func (v vec3) dot(w vec3) float64 { return v[0]*w[0] + v[1]*w[1] + v[2]*w[2] }
func (v vec3) cross(w vec3) vec3 {
	return vec3{v[1]*w[2] - v[2]*w[1], v[2]*w[0] - v[0]*w[2], v[0]*w[1] - v[1]*w[0]}
}
func (v vec3) normalized() vec3 {
	if length := math.Sqrt(v.dot(v)); length != 0 {
		return v.mul(1 / length)
	}
	return v
}

type transform struct {
	axes   [3]vec3
	offset vec3
}

func identityTransform() transform { return transform{axes: [3]vec3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}} }

func (t transform) direction(v vec3) vec3 {
	return t.axes[0].mul(v[0]).add(t.axes[1].mul(v[1])).add(t.axes[2].mul(v[2]))
}

func (t transform) apply(v vec3) vec3 { return t.direction(v).add(t.offset) }

func (t transform) compose(inner transform) transform {
	return transform{[3]vec3{t.direction(inner.axes[0]), t.direction(inner.axes[1]), t.direction(inner.axes[2])}, t.apply(inner.offset)}
}

// BBModel uses absolute pivots. T(p) Rz Ry Rx S T(-p) lets group matrices
// compose directly without introducing bones into the static scene.
func around(p, degrees, scale vec3) transform {
	x, y, z := degrees[0]*math.Pi/180, degrees[1]*math.Pi/180, degrees[2]*math.Pi/180
	sx, cx := math.Sincos(x)
	sy, cy := math.Sincos(y)
	sz, cz := math.Sincos(z)
	t := transform{axes: [3]vec3{
		{cz * cy, sz * cy, -sy},
		{cz*sy*sx - sz*cx, sz*sy*sx + cz*cx, cy * sx},
		{cz*sy*cx + sz*sx, sz*sy*cx - cz*sx, cy * cx},
	}}
	for i := range t.axes {
		t.axes[i] = t.axes[i].mul(scale[i])
	}
	t.offset = p.sub(t.direction(p))
	return t
}

type vertex struct {
	position vec3
	uv       uv
}

type triangle struct {
	vertices    [3]vertex
	texture     int
	shade       bool
	doubleSided bool
}

// Corner indices use XYZ bits, with a set bit selecting the upper bound.
// Each face lists its top-left, top-right, bottom-left and bottom-right corners.
var cubeFaces = [...]struct {
	name    string
	corners [4]int
}{
	{"east", [4]int{7, 3, 5, 1}}, {"west", [4]int{2, 6, 0, 4}},
	{"up", [4]int{2, 3, 6, 7}}, {"down", [4]int{4, 5, 0, 1}},
	{"south", [4]int{6, 7, 4, 5}}, {"north", [4]int{3, 2, 1, 0}},
}

func (m *model) cube(dst []triangle, el *element, parent transform, groupTexture json.RawMessage) ([]triangle, error) {
	if el.From == nil || el.To == nil || !validVec(*el.From) || !validVec(*el.To) || math.Abs(el.Inflate) > 1e7 {
		return nil, fmt.Errorf("missing or invalid cube bounds")
	}
	stretch := vec3{1, 1, 1}
	if el.Stretch != nil {
		stretch = *el.Stretch
	}
	if !validVec(stretch) {
		return nil, fmt.Errorf("invalid cube stretch")
	}
	from, to := *el.From, *el.To
	for axis := range from {
		center := (from[axis] + to[axis]) / 2
		half := (math.Abs(to[axis]-from[axis])/2 + el.Inflate) * stretch[axis]
		from[axis], to[axis] = center-half, center+half
		if from[axis] == to[axis] {
			to[axis] += 0.001
		}
	}
	rescale := vec3{1, 1, 1}
	if el.Rescale {
		for i, degrees := range el.Rotation {
			angle := math.Mod(math.Abs(degrees), 90)
			factor := 1 / math.Cos(min(angle, 90-angle)*math.Pi/180)
			rescale[(i+1)%3] *= factor
			rescale[(i+2)%3] *= factor
		}
	}
	world := parent.compose(around(el.Origin, el.Rotation, rescale))
	var corners [8]vec3
	for i := range corners {
		p := from
		for axis := range p {
			if i&(1<<axis) != 0 {
				p[axis] = to[axis]
			}
		}
		corners[i] = world.apply(p)
	}
	box := el.BoxUV != nil && *el.BoxUV || el.BoxUV == nil && m.Meta.BoxUV != nil && *m.Meta.BoxUV
	for i, direction := range cubeFaces {
		f, exists := el.Faces[direction.name]
		if !exists && el.Faces != nil || !enabled(f.Enabled) || string(f.Texture) == "null" {
			continue
		}
		tex := m.textureIndex(f.Texture, groupTexture)
		var rect [4]float64
		if box {
			rect = m.boxUV(el, i)
		} else if len(f.UV) != 0 {
			if err := json.Unmarshal(f.UV, &rect); err != nil {
				return nil, fmt.Errorf("invalid %s face UV: %w", direction.name, err)
			}
		}
		coords := [4]uv{{rect[0], rect[1]}, {rect[2], rect[1]}, {rect[0], rect[3]}, {rect[2], rect[3]}}
		rotation := (f.Rotation%360 + 360) % 360
		for range rotation / 90 {
			coords = [4]uv{coords[2], coords[0], coords[3], coords[1]}
		}
		var verts [4]vertex
		for j, k := range direction.corners {
			verts[j] = vertex{corners[k], m.normalizedUV(coords[j], tex)}
		}
		shade := enabled(el.Shade)
		dst = append(dst, triangle{[3]vertex{verts[0], verts[2], verts[1]}, tex, shade, false}, triangle{[3]vertex{verts[2], verts[3], verts[1]}, tex, shade, false})
	}
	return dst, nil
}

func (m *model) boxUV(el *element, side int) [4]float64 {
	x, y, z := math.Abs((*el.To)[0]-(*el.From)[0]), math.Abs((*el.To)[1]-(*el.From)[1]), math.Abs((*el.To)[2]-(*el.From)[2])
	if m.Meta.Format != "modded_entity" {
		x, y, z = math.Floor(x+1e-7), math.Floor(y+1e-7), math.Floor(z+1e-7)
	}
	var rects = [6][4]float64{
		{0, z, z, z + y}, {z + x, z, z + x + z, z + y}, {z + x, z, z, 0},
		{z + 2*x, 0, z + x, z}, {2*z + x, z, 2*z + 2*x, z + y}, {z, z, z + x, z + y},
	}
	mirror := el.MirrorUV || (m.version[0] < 4 || m.version[0] == 4 && m.version[1] < 5) && el.Shade != nil && !*el.Shade
	if mirror && side < 2 {
		side = 1 - side
	}
	r := rects[side]
	if mirror {
		r[0], r[2] = r[2], r[0]
	}
	for i := range r {
		r[i] += el.UVOffset[i%2]
	}
	return r
}

func (m *model) mesh(dst []triangle, el *element, parent transform, groupTexture json.RawMessage) ([]triangle, error) {
	scale := vec3{1, 1, 1}
	if el.Scale != nil {
		scale = *el.Scale
	}
	if !validVec(scale) {
		return nil, fmt.Errorf("invalid mesh scale")
	}
	world := parent.compose(around(el.Origin, el.Rotation, scale))
	keys := make([]string, 0, len(el.Faces))
	for key := range el.Faces {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		f := el.Faces[key]
		if len(f.Vertices) < 3 || !enabled(f.Enabled) || string(f.Texture) == "null" {
			continue
		}
		if len(f.Vertices) > 4 {
			return nil, fmt.Errorf("mesh face %q has more than four vertices", key)
		}
		tex := m.textureIndex(f.Texture, groupTexture)
		var coords map[string]uv
		if err := json.Unmarshal(f.UV, &coords); len(f.UV) != 0 && err != nil {
			return nil, fmt.Errorf("invalid mesh UV: %w", err)
		}
		var verts [4]vertex
		for j, name := range f.Vertices {
			p, ok := el.Vertices[name]
			if !ok || !validVec(p) {
				return nil, fmt.Errorf("invalid mesh vertex %q", name)
			}
			verts[j] = vertex{world.apply(p.add(el.Origin)), m.normalizedUV(coords[name], tex)}
		}
		for j := 1; j < len(f.Vertices)-1; j++ {
			dst = append(dst, triangle{[3]vertex{verts[0], verts[j], verts[j+1]}, tex, enabled(el.Shade), true})
		}
		if len(dst) > maxTriangles {
			return nil, fmt.Errorf("triangle limit exceeded")
		}
	}
	return dst, nil
}
