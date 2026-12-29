package recording

import (
	"context"
	"time"

	"gorm.io/gorm/clause"
	"uvplatform.com/uvp-gb28181/app/gb28181/models"
)

type StorageDay struct {
	DayKey    string `gorm:"primaryKey;size:10" json:"date"`
	UsedBytes int64  `json:"used"`
}

func (StorageDay) TableName() string { return "gb_storage_day" }

type StoragePlan struct {
	ID           uint64 `json:"id"`
	Name         string `json:"name"`
	PolicyID     uint64 `json:"policy"`
	SliceMinutes int    `json:"slice"`
}

type StorageOverview struct {
	Pools    []Pool        `json:"pools"`
	Policies []Policy      `json:"policies"`
	Plans    []StoragePlan `json:"plans"`
	Days     []StorageDay  `json:"days"`
	Speed    int64         `json:"speed"`
	Today    int64         `json:"today"`
	Queued   int64         `json:"queued"`
	Failed   int64         `json:"failed"`
}

func (s *Storage) usage(ctx context.Context) (map[uint64]int64, error) {
	totals := map[uint64]int64{}
	for _, side := range []string{"local", "remote"} {
		var sums []struct {
			PoolID uint64
			Total  int64
		}
		if err := s.db.WithContext(ctx).Model(&StorageJob{}).Where(side + "_ready = 1").Select(side + "_id AS pool_id, SUM(size_bytes) AS total").Group(side + "_id").Scan(&sums).Error; err != nil {
			return nil, err
		}
		for _, v := range sums {
			totals[v.PoolID] += v.Total
		}
	}
	return totals, nil
}

func (s *Storage) sample(ctx context.Context, now time.Time) {
	sums, e := s.usage(ctx)
	if e != nil {
		return
	}
	var total int64
	for _, n := range sums {
		total += n
	}
	db := s.db.WithContext(ctx)
	var pools []Pool
	if db.Where("acknowledged=1").Find(&pools).Error == nil {
		for _, p := range pools {
			if float64(sums[p.ID]) < p.Capacity*1e10*float64(p.Threshold) {
				db.Model(&p).Update("acknowledged", 0)
			}
		}
	}
	db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "day_key"}}, DoUpdates: clause.AssignmentColumns([]string{"used_bytes"})}).Create(&StorageDay{DayKey: now.Format(time.DateOnly), UsedBytes: total})
}

func (s *Storage) Overview(ctx context.Context, dept uint) (StorageOverview, error) {
	db := s.db.WithContext(ctx)
	out := StorageOverview{Plans: []StoragePlan{}}
	sums, e := s.usage(ctx)
	if e != nil {
		return out, e
	}
	if e = db.Order("id DESC").Find(&out.Pools).Error; e != nil {
		return out, e
	}
	for i, p := range out.Pools {
		out.Pools[i].Used = sums[p.ID]
		if p.Kind == NFS {
			out.Pools[i].NFSConfig, _ = decodeNFS(p.Address)
			if status, ok := s.nfsHealth.Load(p.ID); ok {
				out.Pools[i].NFSHealth = status.(*NFSHealth)
			}
		}
	}
	if e = db.Order("id DESC").Find(&out.Policies).Error; e != nil {
		return out, e
	}
	if e = db.Model(&models.GbRecordingPlan{}).Select("gb_recording_plan.id, gb_recording_plan.name, COALESCE(sb.policy_id,0) as policy_id, COALESCE(sb.slice_minutes,0) as slice_minutes").Joins("LEFT JOIN gb_storage_binding sb ON sb.plan_id=gb_recording_plan.id").Where("gb_recording_plan.owner_dept_id=?", dept).Order("gb_recording_plan.id DESC").Scan(&out.Plans).Error; e != nil {
		return out, e
	}
	now := time.Now()
	if e = db.Where("day_key >= ?", now.AddDate(0, 0, -29).Format(time.DateOnly)).Order("day_key").Find(&out.Days).Error; e != nil {
		return out, e
	}
	today := StorageDay{DayKey: now.Format(time.DateOnly)}
	for _, n := range sums {
		today.UsedBytes += n
	}
	if n := len(out.Days); n > 0 && out.Days[n-1].DayKey == today.DayKey {
		out.Days[n-1] = today
	} else {
		out.Days = append(out.Days, today)
	}
	if e = db.Model(&StorageJob{}).Where("state=?", "queued").Count(&out.Queued).Error; e != nil {
		return out, e
	}
	if e = db.Model(&StorageJob{}).Where("state=? AND acknowledged=0", "failed").Count(&out.Failed).Error; e != nil {
		return out, e
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	e = db.Model(&StorageJob{}).Select("COALESCE(SUM(size_bytes),0)").Where("created_at>=?", day).Scan(&out.Today).Error
	out.Speed = s.speed.Load()
	return out, e
}

type StorageJobQuery struct {
	Page, PageSize, Offset int
	Pool                   uint64
	State, Keyword, Ack    string
}

func (s *Storage) Jobs(ctx context.Context, q StorageJobQuery) ([]StorageJob, int64, error) {
	db := s.db.WithContext(ctx).Model(&StorageJob{})
	if q.State != "" {
		db = db.Where("state=?", q.State)
	}
	if q.Keyword != "" {
		db = db.Where("channel LIKE ?", "%"+q.Keyword+"%")
	}
	if q.Pool > 0 {
		db = db.Where("local_id=? OR remote_id=?", q.Pool, q.Pool)
	}
	if q.Ack == "0" || q.Ack == "1" {
		db = db.Where("acknowledged=?", q.Ack)
	}
	var total int64
	var rows []StorageJob
	if e := db.Count(&total).Error; e != nil {
		return nil, 0, e
	}
	if q.PageSize < 1 || q.PageSize > 100 {
		q.PageSize = 20
	}
	// Capacity alerts precede failed transfers in the combined alert list.
	// Its first transfer may start partway through a page.
	offset := max(q.Offset, 0)
	if q.Page > 1 {
		offset = (q.Page - 1) * q.PageSize
	}
	e := db.Order("updated_at DESC, file_id DESC").Limit(q.PageSize).Offset(offset).Find(&rows).Error
	for i, j := range rows {
		if v, ok := s.running.Load(j.FileID); ok {
			rows[i].Progress = int(v.(*transfer).percent.Load())
		} else if j.State == "complete" {
			rows[i].Progress = 100
		}
	}
	return rows, total, e
}
