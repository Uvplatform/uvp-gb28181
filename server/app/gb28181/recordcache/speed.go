package recordcache

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// GormSpeedSource 只读取已保存的配置和目录，不为下载额外发起 SIP 查询。
type GormSpeedSource struct{ db *gorm.DB }

func NewGormSpeedSource(db *gorm.DB) *GormSpeedSource { return &GormSpeedSource{db: db} }

// MaxDownloadSpeed 返回设备支持的**最大合法档位**；无记录 / 解析不出时返回 0。
func (s *GormSpeedSource) MaxDownloadSpeed(ctx context.Context, devicePK int64, targetCode string) int {
	if s == nil || s.db == nil || devicePK == 0 {
		return 0
	}
	code := strings.TrimSpace(targetCode)
	db := s.db.WithContext(ctx)
	configSpeed := func(targets ...string) int {
		var row struct{ PayloadJSON string }
		query := db.Table("gb_device_config").Select("payload_json").
			Where("device_id = ? AND config_type = ?", devicePK, "VideoParamOpt")
		if len(targets) > 0 {
			query = query.Where("target_code IN ?", targets)
		}
		if err := query.Order("observed_at DESC").Limit(1).Find(&row).Error; err != nil {
			return 0
		}
		return maxSpeedFromPayload(row.PayloadJSON)
	}
	if code == "" {
		return configSpeed()
	}
	// 通道回读优先于目录，设备级配置不能覆盖通道单独声明的能力。
	if speed := configSpeed(code); speed != 0 {
		return speed
	}
	var channel struct{ DeviceCode, DownloadSpeed string }
	err := db.Table("gb_device d").Select("d.device_id AS device_code, ch.download_speed").
		Joins("LEFT JOIN gb_channel ch ON ch.device_id = d.device_id AND ch.channel_id = ? AND ch.catalog_present = ? AND ch.deleted_at IS NULL", code, true).
		Where("d.id = ? AND d.deleted_at IS NULL", devicePK).Limit(1).Find(&channel).Error
	if err == nil {
		if speed := maxDownloadSpeedFromCodes(channel.DownloadSpeed); speed != 0 {
			return speed
		}
	}
	return configSpeed("", channel.DeviceCode)
}

// maxSpeedFromPayload 从 payload_json 里挑出最大的合法档位。
//
// ⛔ 键名做**大小写不敏感**匹配：这一列的历史值既有"键 = XML 元素名"（`DownloadSpeed`）
// 也有协议层 DTO 的 json tag（`downloadSpeed`），两种写法都必须能读；
// 咬定一种会让另一半数据静默变成"没有能力记录"。
func maxSpeedFromPayload(payload string) int {
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return 0
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
		return 0
	}
	raw, ok := lookupCaseInsensitive(decoded, "downloadspeed")
	if !ok {
		return 0
	}
	return maxDownloadSpeedFromCodes(raw)
}

// maxDownloadSpeedFromCodes 把 `1/2/4`（或数字、数组）解析成最大合法档位。
func maxDownloadSpeedFromCodes(value any) int {
	codes := make([]int, 0, 4)
	switch typed := value.(type) {
	case string:
		for _, part := range strings.Split(typed, "/") {
			if number, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
				codes = append(codes, number)
			}
		}
	case float64:
		codes = append(codes, int(typed))
	case []any:
		for _, item := range typed {
			if number, ok := item.(float64); ok {
				codes = append(codes, int(number))
			}
		}
	}
	legal := codes[:0]
	for _, code := range codes {
		if validDownloadSpeed(code) {
			legal = append(legal, code)
		}
	}
	if len(legal) == 0 {
		return 0
	}
	sort.Ints(legal)
	return legal[len(legal)-1]
}

func lookupCaseInsensitive(values map[string]any, key string) (any, bool) {
	for candidate, value := range values {
		if strings.EqualFold(strings.TrimSpace(candidate), key) {
			return value, true
		}
	}
	return nil, false
}
