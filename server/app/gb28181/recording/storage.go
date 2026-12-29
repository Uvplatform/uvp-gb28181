package recording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"uvplatform.com/uvp-gb28181/app/gb28181/cascade/securestore"
	"uvplatform.com/uvp-gb28181/app/gb28181/models"
)

const (
	Disk = iota
	NAS
	S3
	OSS
	NFS
)
const (
	LocalOnly = iota
	RemoteOnly
	Mirror
	Tiered
)

func isObjectStore(kind int) bool { return kind == S3 || kind == OSS }
func isFileStore(kind int) bool   { return kind == Disk || kind == NAS || kind == NFS }

type Pool struct {
	NFSConfig    *NFSConfig `json:"nfs,omitempty" gorm:"-"`
	NFSHealth    *NFSHealth `json:"nfsHealth,omitempty" gorm:"-"`
	ID           uint64     `json:"id"`
	Name         string     `json:"name" gorm:"size:100;uniqueIndex"`
	Kind         int        `json:"type"`
	Path         string     `json:"path"`
	Endpoint     string     `json:"endpoint"`
	Region       string     `json:"region"`
	Bucket       string     `json:"bucket"`
	Address      string     `json:"address"`
	Capacity     float64    `json:"cap"`
	Threshold    int        `json:"limit"`
	VolumeID     string     `json:"-"`
	Credentials  string     `json:"-"`
	Acknowledged int        `json:"acknowledged"`
	Used         int64      `json:"used" gorm:"-"`
}

func (Pool) TableName() string { return "gb_storage_pool" }

type PoolInput struct {
	Pool
	AccessKey string `json:"accessKey"`
	Secret    string `json:"secret"`
}

type Policy struct {
	ID         uint64 `json:"id"`
	Name       string `json:"name" gorm:"size:100;uniqueIndex"`
	Mode       int    `json:"mode" gorm:"column:storage_mode"`
	LocalID    uint64 `json:"local"`
	RemoteID   uint64 `json:"remote"`
	LocalDays  int    `json:"ld"`
	RemoteDays int    `json:"rd"`
	DelayDays  int    `json:"delay"`
}

func (Policy) TableName() string { return "gb_storage_policy" }

type PlanStorage struct {
	PlanID       uint64    `json:"planId" gorm:"primaryKey;autoIncrement:false"`
	PolicyID     uint64    `json:"policyId"`
	SliceMinutes int       `json:"sliceMinutes"`
	UpdatedAt    time.Time `json:"-"`
}

func (PlanStorage) TableName() string { return "gb_storage_binding" }

// Freeze the destinations and deadlines at indexing. Subsequent plan edits
// cannot redirect a retry or shorten retention for an existing recording.
type StorageJob struct {
	Purge        int       `json:"-" gorm:"column:purge_pending"`
	FileID       uint64    `json:"id,string" gorm:"primaryKey;autoIncrement:false"`
	ObjectName   string    `json:"-"`
	Channel      string    `json:"channel"`
	PolicyName   string    `json:"policyName"`
	LocalID      uint64    `json:"local"`
	RemoteID     uint64    `json:"remote"`
	LocalDays    int       `json:"ld"`
	RemoteDays   int       `json:"rd"`
	State        string    `json:"state"`
	SizeBytes    int64     `json:"size"`
	Digest       string    `json:"-"`
	LocalReady   int       `json:"localReady"`
	RemoteReady  int       `json:"remoteReady"`
	Released     int       `json:"released"`
	Attempts     int       `json:"attempts"`
	Acknowledged int       `json:"acknowledged"`
	Reason       string    `json:"reason"`
	EndAt        time.Time `json:"endAt"`
	TransferAt   time.Time `json:"transferAt"`
	NextAt       time.Time `json:"nextAt" gorm:"index"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	Progress     int       `gorm:"-" json:"progress"`
}

func (StorageJob) TableName() string { return "gb_storage_job" }

type Storage struct {
	transport http.RoundTripper
	db        *gorm.DB
	cipher    *securestore.Cipher
	catalog   *CatalogService
	cancel    context.CancelFunc
	done      chan struct{}
	running   sync.Map
	nfsHealth sync.Map
	speed     atomic.Int64
	bytes     atomic.Int64
}

func NewStorage(db *gorm.DB, cipher *securestore.Cipher) *Storage {
	return &Storage{transport: objectTransport, db: db, cipher: cipher, done: make(chan struct{})}
}

func loadRow[T any](db *gorm.DB, id uint64) (T, error) {
	var v T
	r := db.Limit(1).Find(&v, id)
	if r.Error != nil {
		return v, r.Error
	}
	if r.RowsAffected != 1 {
		return v, errors.New("记录不存在")
	}
	return v, nil
}

func (s *Storage) SavePool(ctx context.Context, in PoolInput, test bool) (Pool, error) {
	p := in.Pool
	p.Acknowledged = 0
	p.Used = 0
	p.Credentials, p.VolumeID = "", ""
	p.Name = strings.TrimSpace(p.Name)
	db := s.db.WithContext(ctx)
	if p.Name == "" || len([]rune(p.Name)) > 100 || (!isFileStore(p.Kind) && !isObjectStore(p.Kind)) || p.Capacity <= 0 || p.Capacity > 1000000 || p.Threshold < 1 || p.Threshold > 100 || len(p.Path) > 500 {
		return Pool{}, errors.New("请检查资源名称、类型、路径、配额和阈值")
	}
	p.NFSHealth = nil
	if p.Kind != NFS {
		p.NFSConfig = nil
	}
	if p.Kind == NFS {
		if err := p.configureNFS(); err != nil {
			return Pool{}, err
		}
	} else if isFileStore(p.Kind) {
		if !filepath.IsAbs(p.Path) || filepath.Clean(p.Path) == filepath.VolumeName(p.Path)+string(filepath.Separator) {
			return Pool{}, errors.New("请填写 UVP 服务端已挂载的专用录像目录")
		}
		p.Path = filepath.Clean(p.Path)
		p.Endpoint, p.Bucket, p.Region, p.Address = "", "", "", ""
	} else {
		u, e := url.Parse(p.Endpoint)
		if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && (u.Scheme != "http" || p.Kind != S3)) || strings.TrimSpace(p.Region) == "" || len(p.Region) > 100 || len(p.Endpoint) > 500 || len(p.Bucket) < 3 || len(p.Bucket) > 63 || strings.ContainsAny(p.Bucket, "/\\ :@?#") || strings.Contains(p.Path, "..") {
			return Pool{}, errors.New("请检查 Endpoint、Region、Bucket 及对象前缀")
		}
		p.Endpoint = u.Scheme + "://" + u.Host
		p.Path = strings.Trim(p.Path, "/")
		if p.Kind == OSS {
			p.Address = "Virtual-hosted"
		} else if p.Address != "Virtual-hosted" && p.Address != "Path-style" {
			return Pool{}, errors.New("请选择寻址方式")
		}
	}
	if p.ID > 0 {
		old, e := loadRow[Pool](db, p.ID)
		if e != nil {
			return Pool{}, errors.New("存储资源不存在或读取失败")
		}
		if old.Kind != p.Kind || old.Path != p.Path || old.Endpoint != p.Endpoint || old.Bucket != p.Bucket || old.Region != p.Region || old.Address != p.Address {
			return Pool{}, errors.New("存储位置不可更换，请新建资源，避免历史副本失联")
		}
		p.Credentials, p.VolumeID = old.Credentials, old.VolumeID
	}
	if isObjectStore(p.Kind) {
		if s.cipher == nil {
			return Pool{}, errors.New("存储密钥不可用")
		}
		if in.AccessKey != "" || in.Secret != "" || p.Credentials == "" {
			if in.AccessKey == "" || in.Secret == "" || len(in.AccessKey) > 256 || len(in.Secret) > 512 {
				return Pool{}, errors.New("请同时填写 Access Key 和 Secret")
			}
			plain, _ := json.Marshal([2]string{in.AccessKey, in.Secret})
			envelope, e := s.cipher.Encrypt("storage:"+p.Endpoint+"/"+p.Bucket, plain)
			if e != nil {
				return Pool{}, errors.New("凭据加密失败")
			}
			raw, _ := json.Marshal(envelope)
			p.Credentials = string(raw)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	dest, err := s.destination(ctx, p)
	if err != nil {
		if p.Kind == NFS {
			return Pool{}, err
		}
		return Pool{}, errors.New("初始化存储失败，请检查目录、地址与凭据")
	}
	defer dest.close()
	key := "probe-" + uuid.NewString()
	data := uuid.NewString()
	if err = dest.put(ctx, key, strings.NewReader(data), int64(len(data))); err != nil {
		return Pool{}, errors.New("写入测试失败，请检查存储地址、挂载与权限")
	}
	body, e := dest.get(ctx, key, 0, int64(len(data)), false)
	var got []byte
	if e == nil {
		got, e = io.ReadAll(io.LimitReader(body, 100))
		_ = body.Close()
	}
	if err = dest.remove(ctx, key); err != nil {
		return Pool{}, errors.New("测试文件删除失败，请检查删除权限")
	}
	if e != nil || string(got) != data {
		return Pool{}, errors.New("读取校验失败")
	}
	if test {
		return p, nil
	}
	if p.ID == 0 {
		if isFileStore(p.Kind) {
			p.VolumeID = uuid.NewString()
			if err = dest.put(ctx, ".volume-"+p.VolumeID, strings.NewReader(p.VolumeID), int64(len(p.VolumeID))); err != nil {
				return Pool{}, errors.New("无法写入存储目录标识")
			}
		}
		// Keep the marker even on an ambiguous commit error. It belongs only to this resource.
		err = db.Create(&p).Error
	} else {
		err = db.Model(&p).Select("Name", "Credentials", "Capacity", "Threshold", "Acknowledged").Updates(&p).Error
	}
	if err != nil {
		return Pool{}, errors.New("保存资源失败，请检查名称是否重复")
	}
	if p.Kind == NFS {
		s.setNFSHealth(p.ID, true)
	}
	return p, nil
}

func (s *Storage) SavePolicy(ctx context.Context, p Policy) (Policy, error) {
	db := s.db.WithContext(ctx)
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || len([]rune(p.Name)) > 100 || p.Mode < 0 || p.Mode > Tiered {
		return p, errors.New("请输入有效的策略名称和模式")
	}
	if p.Mode == RemoteOnly {
		p.LocalDays = 0
		p.LocalID = 0
	} else if p.LocalDays < 1 || p.LocalDays > 36500 {
		return p, errors.New("本地保留时间应为 1 到 36500 天")
	}
	if p.Mode == LocalOnly {
		p.RemoteID = 0
		p.RemoteDays = 0
	} else if p.RemoteDays < 1 || p.RemoteDays > 36500 {
		return p, errors.New("远端保留时间应为 1 到 36500 天")
	}
	if p.Mode != Tiered {
		p.DelayDays = 0
	} else if p.DelayDays < 0 || p.DelayDays >= p.LocalDays || p.RemoteDays <= p.LocalDays {
		return p, errors.New("迁移时间应早于本地到期，远端保留期应长于本地")
	}
	if p.LocalID > 0 {
		v, e := loadRow[Pool](db, p.LocalID)
		if e != nil || !isFileStore(v.Kind) {
			return p, errors.New("请选择有效本地资源")
		}
	}
	if p.Mode != LocalOnly {
		v, e := loadRow[Pool](db, p.RemoteID)
		if e != nil || !isObjectStore(v.Kind) {
			return p, errors.New("请选择有效对象存储")
		}
	}
	var err error
	if p.ID == 0 {
		err = db.Create(&p).Error
	} else {
		if _, err = loadRow[Policy](db, p.ID); err != nil {
			return p, errors.New("存储策略不存在或读取失败")
		}
		err = db.Model(&p).Select("*").Omit("id").Updates(&p).Error
	}
	if err != nil {
		return p, errors.New("保存策略失败，请检查名称是否重复")
	}
	return p, nil
}

func (s *Storage) Bind(ctx context.Context, dept uint, items []PlanStorage) error {
	if len(items) == 0 || len(items) > 500 {
		return errors.New("请选择 1 到 500 个计划")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, item := range items {
			if plan, err := loadRow[models.GbRecordingPlan](tx, item.PlanID); err != nil || plan.OwnerDeptID != dept {
				return errors.New("录像计划不存在")
			}
			if item.PolicyID != 0 {
				if _, err := loadRow[Policy](tx, item.PolicyID); err != nil {
					return errors.New("存储策略不存在")
				}
			}
			switch item.SliceMinutes {
			case 0, 1, 5, 10, 15, 30, 60:
			default:
				return errors.New("切片时间无效")
			}
			if err := tx.Where("plan_id = ?", item.PlanID).Delete(&PlanStorage{}).Error; err != nil {
				return err
			}
			if item.PolicyID != 0 || item.SliceMinutes != 0 {
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func channelStorage(db *gorm.DB, id uint) *gorm.DB {
	return db.Table("gb_storage_binding AS sb").Joins("JOIN gb_recording_plan_binding AS b ON b.plan_id=sb.plan_id").Joins("JOIN gb_recording_plan AS p ON p.id=b.plan_id AND p.deleted_at IS NULL").Where("b.channel_id = ?", id)
}

func (r *GormRepo) indexStorage(tx *gorm.DB, f *models.GbRecordingFile, now time.Time) error {
	if r.storage == nil || f.MetadataState != models.RecordingMetadataComplete || f.ChannelID == 0 || f.OwnerType == models.RecordingOwnerPushIngest || f.StartTime == nil || f.StartTime.IsZero() {
		return nil
	}
	var p Policy
	row := channelStorage(tx, f.ChannelID).
		Joins("JOIN gb_storage_policy AS sp ON sp.id=sb.policy_id").
		Where("sb.updated_at <= ? AND b.assigned_at <= ?", *f.StartTime, *f.StartTime).
		Where("NOT EXISTS (SELECT 1 FROM gb_storage_job WHERE file_id=?)", f.ID).
		Select("sp.*").Limit(1).Scan(&p)
	if row.Error != nil || p.ID == 0 {
		return row.Error
	}
	end := *f.StartTime
	if t := endTime(f.StartTime, f.TimeLen); t != nil {
		end = *t
	}
	job := StorageJob{FileID: f.ID, ObjectName: fmt.Sprintf("%s/%d/%s.mp4", end.Format("2006/01/02"), f.ChannelID, uuid.NewString()), Channel: preferredName(f.ChannelName, f.ChannelCode), PolicyName: p.Name, LocalID: p.LocalID, RemoteID: p.RemoteID, LocalDays: p.LocalDays, RemoteDays: p.RemoteDays, EndAt: end, TransferAt: end.AddDate(0, 0, p.DelayDays), State: "queued", NextAt: now}
	if f.FileSize != nil {
		job.SizeBytes = int64(*f.FileSize)
	}
	return tx.Create(&job).Error
}
