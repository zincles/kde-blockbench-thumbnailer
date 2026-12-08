// Package bbmodel renders static thumbnails of Blockbench projects.
package bbmodel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

const (
	maxModelBytes = 32 << 20
	maxNodes      = 16384
	maxTriangles  = 50000
)

type vec3 [3]float64
type uv [2]float64

type model struct {
	Meta struct {
		Version    string `json:"format_version"`
		OldVersion string `json:"format"`
		Format     string `json:"model_format"`
		BoneRig    bool   `json:"bone_rig"`
		BoxUV      *bool  `json:"box_uv"`
	} `json:"meta"`
	Resolution struct {
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
	} `json:"resolution"`
	Elements []element         `json:"elements"`
	Cubes    []element         `json:"cubes"`
	Groups   []group           `json:"groups"`
	Outliner []json.RawMessage `json:"outliner"`
	Textures []texture         `json:"textures"`
	version  [2]int
}

type group struct {
	ID       string          `json:"uuid"`
	Origin   vec3            `json:"origin"`
	Rotation vec3            `json:"rotation"`
	Visible  *bool           `json:"visibility"`
	Texture  json.RawMessage `json:"texture"`
}

type element struct {
	group
	Kind     string          `json:"type"`
	From     *vec3           `json:"from"`
	To       *vec3           `json:"to"`
	Stretch  *vec3           `json:"stretch"`
	Scale    *vec3           `json:"scale"`
	Inflate  float64         `json:"inflate"`
	Rescale  bool            `json:"rescale"`
	Shade    *bool           `json:"shade"`
	BoxUV    *bool           `json:"box_uv"`
	MirrorUV bool            `json:"mirror_uv"`
	UVOffset uv              `json:"uv_offset"`
	Faces    map[string]face `json:"faces"`
	Vertices map[string]vec3 `json:"vertices"`
}

type face struct {
	UV       json.RawMessage `json:"uv"`
	Texture  json.RawMessage `json:"texture"`
	Rotation int             `json:"rotation"`
	Enabled  *bool           `json:"enabled"`
	Vertices []string        `json:"vertices"`
}

func readModel(r io.Reader) (*model, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxModelBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxModelBytes {
		return nil, fmt.Errorf("model exceeds %d MiB", maxModelBytes>>20)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<lz>")) {
		return nil, fmt.Errorf("compressed Blockbench projects are unsupported")
	}
	var m model
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("invalid BBModel JSON: %w", err)
	}
	version := m.Meta.Version
	if version == "" {
		version = m.Meta.OldVersion
	}
	parts := strings.SplitN(version, ".", 3)
	if len(parts) < 2 {
		return nil, fmt.Errorf("missing or invalid BBModel format version")
	}
	for i := range m.version {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid BBModel format version %q", version)
		}
		m.version[i] = n
	}
	if m.version[0] > 5 {
		return nil, fmt.Errorf("unsupported BBModel format version %q", version)
	}
	if m.Meta.Format == "" {
		m.Meta.Format = "java_block"
		if m.Meta.BoneRig {
			m.Meta.Format = "bedrock_old"
		}
	}
	if m.Elements == nil {
		m.Elements = m.Cubes
	}
	if len(m.Elements) > maxNodes || len(m.Groups) > maxNodes || len(m.Textures) > 512 {
		return nil, fmt.Errorf("model exceeds the element, group or texture limit")
	}
	return &m, nil
}

func (m *model) triangles() ([]triangle, error) {
	groups := make(map[string]*group, len(m.Groups))
	for i := range m.Groups {
		g := &m.Groups[i]
		if g.ID == "" || groups[g.ID] != nil {
			return nil, fmt.Errorf("missing or duplicate group UUID %q", g.ID)
		}
		groups[g.ID] = g
	}
	type placement struct {
		transform transform
		visible   bool
		texture   json.RawMessage
	}
	identity := placement{transform: identityTransform(), visible: true}
	placements := make(map[string]placement, len(m.Elements))
	seen := make(map[string]bool, len(m.Groups))
	count := 0
	var walk func([]json.RawMessage, placement, int) error
	walk = func(nodes []json.RawMessage, parent placement, level int) error {
		if level > 128 {
			return fmt.Errorf("group nesting limit exceeded")
		}
		for _, node := range nodes {
			count++
			if count > maxNodes*2 {
				return fmt.Errorf("outliner entry limit exceeded")
			}
			if len(node) != 0 && node[0] == '"' {
				var id string
				if err := json.Unmarshal(node, &id); err != nil {
					return err
				}
				if _, exists := placements[id]; exists {
					return fmt.Errorf("duplicate outliner element %q", id)
				}
				placements[id] = parent
				continue
			}
			var entry struct {
				group
				Children []json.RawMessage `json:"children"`
			}
			if err := json.Unmarshal(node, &entry); err != nil {
				return fmt.Errorf("invalid outliner group: %w", err)
			}
			if entry.ID == "" || seen[entry.ID] {
				return fmt.Errorf("missing or duplicate outliner group UUID %q", entry.ID)
			}
			seen[entry.ID] = true
			g := entry.group
			if saved := groups[g.ID]; saved != nil {
				g = *saved
			}
			if !validVec(g.Origin) || !validVec(g.Rotation) {
				return fmt.Errorf("invalid transform for group %q", g.ID)
			}
			rotation := g.Rotation
			if m.version[0] < 3 || (m.version[0] == 3 && m.version[1] < 2) {
				rotation[2] = -rotation[2]
			}
			child := placement{parent.transform.compose(around(g.Origin, rotation, vec3{1, 1, 1})), parent.visible && enabled(g.Visible), g.Texture}
			if err := walk(entry.Children, child, level+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(m.Outliner, identity, 0); err != nil {
		return nil, err
	}

	var triangles []triangle
	ids := make(map[string]bool, len(m.Elements))
	for i := range m.Elements {
		el := &m.Elements[i]
		if el.ID != "" {
			if ids[el.ID] {
				return nil, fmt.Errorf("duplicate element UUID %q", el.ID)
			}
			ids[el.ID] = true
		}
		place, found := placements[el.ID]
		if !found {
			place = identity
		}
		if !place.visible || !enabled(el.Visible) {
			continue
		}
		if !validVec(el.Origin) || !validVec(el.Rotation) {
			return nil, fmt.Errorf("invalid transform for element %q", el.ID)
		}
		var err error
		switch el.Kind {
		case "", "cube":
			triangles, err = m.cube(triangles, el, place.transform, place.texture)
		case "mesh":
			triangles, err = m.mesh(triangles, el, place.transform, place.texture)
		}
		if err != nil {
			return nil, fmt.Errorf("element %q: %w", el.ID, err)
		}
		if len(triangles) > maxTriangles {
			return nil, fmt.Errorf("triangle limit exceeded")
		}
	}
	if len(triangles) == 0 {
		return nil, fmt.Errorf("model contains no supported visible faces")
	}
	return triangles, nil
}

func enabled(value *bool) bool { return value == nil || *value }

func validVec(v vec3) bool {
	for _, value := range v {
		if math.IsNaN(value) || math.Abs(value) > 1e7 {
			return false
		}
	}
	return true
}
