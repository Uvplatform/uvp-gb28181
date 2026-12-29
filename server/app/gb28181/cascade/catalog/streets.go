package catalog

import (
	"fmt"
	"strings"

	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/model"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/repository"
	"uvplatform.com/uvp-gb28181/app/gb28181/resource"
)

// StreetPublication describes only channels already in the authorized snapshot.
// Local node IDs and the mapping table never appear in the Catalog XML.
type StreetPublication struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Mode   string `json:"mode"`
	Target string `json:"target,omitempty"`
}

// streetGroups keeps the same ID for each district and street even if the set
// of shared channels changes. 215 and 216 have separate code spaces. A clash
// with a pre-existing ID fails the snapshot instead of silently rebinding it.
func streetGroups(system string, parent, street resource.Node) []resource.Node {
	prefix := street.Code[:6] + "00" + system[8:10]
	root := resource.Node{ID: parent.ID, Kind: resource.Group, Name: parent.Name, Code: prefix + "2159" + system[14:]}
	leaf := resource.Node{ID: street.ID, Kind: resource.Group, Name: street.Name, ParentID: parent.ID, Code: prefix + "2169" + system[17:] + street.Code[6:]}
	return []resource.Node{root, leaf}
}

// applyStreetPolicy resolves the fourth level before synthesizing civil nodes.
// A direct municipality can report a street under a 4-digit city. Never derive
// an invented 8-digit parent by chopping the final digit off a 9-digit code.
func applyStreetPolicy(project repository.ProjectionSnapshot, paths map[uint64]resourcePaths, options model.DirectoryOptions) (map[string]string, map[uint64]StreetPublication, error) {
	parents := map[string]string{}
	streets := map[uint64]StreetPublication{}
	if !project.Platform.PublishCivil {
		return parents, streets, nil
	}
	private := map[uint64]bool{}
	for _, b := range project.Bindings {
		private[b.SourceChannelID] = true
	}
	for _, ch := range project.Channels {
		if ch.ParentOverride != "" {
			private[ch.SourceChannelID] = true
		}
	}
	nativeUnits := map[string]bool{}
	for _, p := range paths {
		if len(p.civil) > 0 {
			if leaf := p.civil[len(p.civil)-1]; len(leaf.Code) == 8 {
				nativeUnits[leaf.Code] = true
			}
		}
	}
	for id, path := range paths {
		if len(path.civil) == 0 {
			continue
		}
		leaf := path.civil[len(path.civil)-1]
		if !isStreetCode(leaf.Code) {
			continue
		}
		if len(path.civil) == 1 {
			return nil, nil, fmt.Errorf("%w: 街道 %s 缺少上级行政区划", ErrInvalidProjection, leaf.Code)
		}
		path.civil = path.civil[:len(path.civil)-1]
		parent := path.civil[len(path.civil)-1]
		if (len(parent.Code) != 4 && len(parent.Code) != 6) || !strings.HasPrefix(leaf.Code, parent.Code) {
			return nil, nil, fmt.Errorf("%w: 街道和上级行政区划编码不匹配", ErrInvalidProjection)
		}
		detail := StreetPublication{Code: leaf.Code, Name: leaf.Name, Mode: model.StreetStandard, Target: parent.Code}
		switch options.StreetMode {
		case model.StreetMapping:
			if unit := options.StreetMappings[leaf.Code]; unit != "" {
				if nativeUnits[unit] {
					return nil, nil, fmt.Errorf("%w: 街道映射与已发布的基层接入单位 %s 冲突", ErrInvalidProjection, unit)
				}
				leaf.Code = unit
				path.civil = append(path.civil, leaf)
				detail.Mode, detail.Target = model.StreetMapping, unit
			}
		case model.StreetUVP:
			path.civil = append(path.civil, leaf)
			parents[leaf.Code] = parent.Code
			detail.Mode, detail.Target = model.StreetUVP, leaf.Code
		case model.StreetBusiness:
			if project.Platform.PublishGroup && !private[id] {
				system := project.Platform.LocalDeviceID
				if validatePublishedID(system) != nil || system[10:13] != "200" {
					return nil, nil, fmt.Errorf("%w: 街道转分组需要 200 类型的本平台系统编码", ErrInvalidProjection)
				}
				path.group = streetGroups(system, parent, leaf)
				path.generated = true
				detail.Mode, detail.Target = model.StreetBusiness, path.group[1].Code
			}
		}
		paths[id] = path
		streets[id] = detail
	}
	return parents, streets, nil
}

func isStreetCode(code string) bool {
	return len(code) == 9 && !strings.HasPrefix(code, "00") && strings.Trim(code, "0123456789") == ""
}
