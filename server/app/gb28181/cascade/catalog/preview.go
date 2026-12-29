package catalog

import (
	"slices"
	"strings"
)

type PreviewNode struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type PreviewRow struct {
	ChannelID   uint64             `json:"channelId"`
	Name        string             `json:"name"`
	PublishedID string             `json:"publishedId"`
	Civil       string             `json:"civil"`
	Group       string             `json:"group"`
	CivilPath   []PreviewNode      `json:"civilPath,omitempty"`
	GroupPath   []PreviewNode      `json:"groupPath,omitempty"`
	Street      *StreetPublication `json:"street,omitempty"`
}

func pathLabel(nodes []PreviewNode) string {
	labels := make([]string, len(nodes))
	for i, n := range nodes {
		labels[i] = n.Name
	}
	return strings.Join(labels, " / ")
}

// Both preview entry points show paths from the actual outbound items. No
// ambient nodes, unrelated grants or out-of-scope channel names are returned.
func (s Snapshot) PreviewRows(visible map[uint64]bool, civil bool) ([]PreviewRow, int) {
	byID := map[string]CatalogItem{}
	for _, item := range s.Items {
		if _, channel := s.LookupPublishedChannel(item.ID); !channel {
			byID[item.ID] = item
		}
	}
	rows := make([]PreviewRow, 0, len(visible))
	for _, item := range s.Items {
		t, ok := s.LookupPublishedChannel(item.ID)
		if !ok || !visible[t.SourceChannelID] {
			continue
		}
		row := PreviewRow{ChannelID: t.SourceChannelID, Name: item.Name, PublishedID: item.ID}
		if civil {
			code := item.CivilCode
			street := byID[code]
			if len(code) == 9 && street.Kind == CatalogItemCivil {
				code = street.ParentID
			}
			for i := 2; i <= len(code); i += 2 {
				if n := byID[code[:i]]; n.Kind == CatalogItemCivil {
					row.CivilPath = append(row.CivilPath, PreviewNode{n.ID, n.Name})
				}
			}
			if len(item.CivilCode) == 9 && street.Kind == CatalogItemCivil {
				row.CivilPath = append(row.CivilPath, PreviewNode{street.ID, street.Name})
			}
		}
		parent := item.ParentID
		if _, org, grouped := strings.Cut(parent, "/"); grouped {
			parent = org
		}
		for len(row.GroupPath) < 18 && parent != "" {
			n, ok := byID[parent]
			if !ok || n.Kind == CatalogItemPlatform && len(row.GroupPath) > 0 {
				break
			}
			name := n.Name
			if name == "" {
				name = n.ID
			}
			row.GroupPath = append(row.GroupPath, PreviewNode{n.ID, name})
			parent = n.ParentID
			if parent == "" && n.Kind == CatalogItemVirtualOrganization {
				parent = n.BusinessGroupID
			}
		}
		slices.Reverse(row.GroupPath)
		row.Civil, row.Group = pathLabel(row.CivilPath), pathLabel(row.GroupPath)
		if detail, ok := s.Streets[t.SourceChannelID]; ok {
			row.Street = &detail
		}
		rows = append(rows, row)
	}
	skipped := 0
	for _, id := range s.SkippedChannelIDs {
		if visible[id] {
			skipped++
		}
	}
	return rows, skipped
}
