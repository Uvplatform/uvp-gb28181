package recording

import (
	"context"

	"gorm.io/gorm"

	"uvplatform.com/uvp-gb28181/app/gb28181/models"
)

// LookupChannelRetentionDays 按通道查找录像计划里单独设置的保存天数。
//
// 口径：
//   - 一个通道最多绑定一个录像计划（gb_recording_plan_binding.channel_id 唯一）；
//   - 计划未单独设置（retention_days <= 0）或已删除时不在结果里，
//     调用方回落到全局「云端录像默认保留天数」；
//   - 计划停用但绑定仍在，保存天数同样生效，避免停用瞬间已录文件到期时间跳变。
//
// 在用通道实时读取当前计划。通道永久删除时归档当时的覆盖天数，供历史文件和迟到的索引使用。
func LookupChannelRetentionDays(ctx context.Context, db *gorm.DB, channelIDs []uint) (map[uint]int, error) {
	result := make(map[uint]int)
	if db == nil || len(channelIDs) == 0 {
		return result, nil
	}
	var rows []struct {
		ChannelID     uint
		RetentionDays int
	}
	err := db.WithContext(ctx).
		Table("gb_recording_plan_binding AS b").
		Select("b.channel_id AS channel_id, p.retention_days AS retention_days").
		Joins("JOIN gb_recording_plan AS p ON p.id = b.plan_id").
		Where("b.channel_id IN ? AND p.deleted_at IS NULL AND p.retention_days > 0", channelIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ChannelID] = row.RetentionDays
	}
	var retired []models.GbRecordingRetiredChannelRetention
	if err := db.WithContext(ctx).Where("channel_id IN ?", channelIDs).Find(&retired).Error; err != nil {
		return nil, err
	}
	for _, row := range retired {
		if _, active := result[row.ChannelID]; !active {
			result[row.ChannelID] = row.RetentionDays
		}
	}
	return result, nil
}
