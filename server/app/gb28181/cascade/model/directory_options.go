package model

import (
	"encoding/json"
	"errors"
	"strings"
)

// DirectoryOptions belongs to a single upstream. An empty column retains the
// original publication rules, including existing platform-specific bindings.
type DirectoryOptions struct {
	StreetMode     string            `json:"streetMode"`
	StreetMappings map[string]string `json:"streetMappings,omitempty"`
	GroupSource    string            `json:"groupSource"`
}

const (
	StreetStandard    = "standard"
	StreetMapping     = "mapping"
	StreetBusiness    = "business"
	StreetUVP         = "uvp"
	GroupResource     = "resource"
	GroupPrivateFirst = "privateFirst"
)

func (o DirectoryOptions) Normalize() (DirectoryOptions, error) {
	if o.StreetMode == "" {
		o.StreetMode = StreetStandard
	}
	if o.GroupSource == "" {
		o.GroupSource = GroupPrivateFirst
	}
	switch o.StreetMode {
	case StreetStandard, StreetMapping, StreetBusiness, StreetUVP:
	default:
		return o, errors.New("无效的街道发布方式")
	}
	if o.GroupSource != GroupResource && o.GroupSource != GroupPrivateFirst {
		return o, errors.New("无效的业务分组来源")
	}
	seen := make(map[string]bool, len(o.StreetMappings))
	for code, target := range o.StreetMappings {
		if !digitsOfLength(code, 9) || !digitsOfLength(target, 8) || code[:6] != target[:6] || strings.HasSuffix(target, "00") {
			return o, errors.New("映射需使用 9 位街道码和同区县的 8 位基层接入单位编码，末两位不能为 00")
		}
		if seen[target] {
			return o, errors.New("不同街道不能映射到同一基层接入单位编码")
		}
		seen[target] = true
	}
	return o, nil
}

func digitsOfLength(code string, n int) bool {
	if len(code) != n || strings.HasPrefix(code, "00") {
		return false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (o DirectoryOptions) Encode() (string, error) {
	normalized, err := o.Normalize()
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(normalized)
	return string(data), err
}

func (p GbCascadePlatform) DirectoryOptions() (DirectoryOptions, error) {
	var o DirectoryOptions
	if p.DirectoryOptionsJSON != "" {
		if err := json.Unmarshal([]byte(p.DirectoryOptionsJSON), &o); err != nil {
			return o, errors.New("无法读取平台目录发布设置")
		}
	}
	return o.Normalize()
}

// Resource publication has no requirement for a manually created private 215 root.
func (p GbCascadePlatform) UsesResourceGroups() bool {
	o, err := p.DirectoryOptions()
	return err == nil && (o.GroupSource == GroupResource || p.PublishCivil && o.StreetMode == StreetBusiness)
}
