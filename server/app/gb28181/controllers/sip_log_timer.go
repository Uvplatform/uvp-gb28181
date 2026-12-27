package controllers

import (
	"errors"
	"time"

	"go.uber.org/zap"

	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	"uvplatform.com/uvp-gb28181/app/global/app"
	"uvplatform.com/uvp-gb28181/app/logcleanup"
)

func currentSIPLog() SIPLogUpdateResult {
	c := app.ConfigYml
	minutes := gbconfig.SIPTraceAutoCloseMinutesFrom(c)
	result := SIPLogUpdateResult{AutoCloseMinutes: &minutes}
	if c != nil && c.GetBool(gbconfig.SIPTraceEnabledConfigKey) {
		result.Enabled = true
		result.ExpiresAt = c.GetString(gbconfig.SIPTraceExpiresAtConfigKey)
	}
	return result
}

// The server owns the deadline. Round-tripping an aggregate settings form
// must neither extend the current capture nor reopen an expired one.
func prepareSIPLog(next *SIPLogUpdateResult, previous SIPLogUpdateResult, now time.Time) error {
	next.ApplyError = ""
	if next.AutoCloseMinutes == nil {
		next.AutoCloseMinutes = previous.AutoCloseMinutes
	}
	if *next.AutoCloseMinutes < 1 || *next.AutoCloseMinutes > gbconfig.MaxSIPTraceAutoCloseMinutes {
		return errors.New("SIP 日志采集时长须为 1 至 1440 分钟的整数")
	}
	switch {
	case !next.Enabled:
		next.ExpiresAt = ""
	case next.ExpiresAt != "" && next.ExpiresAt != previous.ExpiresAt:
		return errors.New("SIP 日志采集状态已变化，请刷新后重新开启")
	case previous.Enabled && previous.ExpiresAt != "" && *next.AutoCloseMinutes == *previous.AutoCloseMinutes:
		next.ExpiresAt = previous.ExpiresAt
	default:
		next.ExpiresAt = now.UTC().Add(time.Duration(*next.AutoCloseMinutes) * time.Minute).Format(time.RFC3339Nano)
	}
	return nil
}

// Restore the original wall-clock deadline once per process, never per SIP
// reload. Old configurations with enabled=true get one bounded first window.
func (sc *ServiceConfigController) StartSIPLogTimer(stopTrace func() error) {
	unlock := logcleanup.LockConfig()
	defer unlock()
	sc.stopTrace = stopTrace
	state := currentSIPLog()
	if state.Enabled && state.ExpiresAt == "" {
		state.ExpiresAt = time.Now().UTC().Add(time.Duration(*state.AutoCloseMinutes) * time.Minute).Format(time.RFC3339Nano)
		app.ConfigYml.Set(gbconfig.SIPTraceExpiresAtConfigKey, state.ExpiresAt)
		if err := app.ConfigYml.SaveConfig(); err != nil {
			// No durable deadline means a restart could indefinitely extend capture.
			app.ConfigYml.Set(gbconfig.SIPTraceEnabledConfigKey, false)
			app.ConfigYml.Set(gbconfig.SIPTraceExpiresAtConfigKey, "")
			state.ExpiresAt = ""
			logSIPTimerError("save_deadline", err)
		}
	}
	sc.scheduleSIPLogLocked(state.ExpiresAt)
}

func (sc *ServiceConfigController) StopSIPLogTimer() {
	unlock := logcleanup.LockConfig()
	defer unlock()
	sc.stopTrace = nil
	sc.scheduleSIPLogLocked("")
}

func (sc *ServiceConfigController) scheduleSIPLogLocked(expires string) {
	if sc.sipLogTimer != nil {
		sc.sipLogTimer.Stop()
		sc.sipLogTimer = nil
	}
	if expires == "" || sc.stopTrace == nil {
		return
	}
	deadline, _ := time.Parse(time.RFC3339Nano, expires)
	sc.sipLogTimer = time.AfterFunc(time.Until(deadline), func() { sc.expireSIPLog(expires) })
}

func (sc *ServiceConfigController) expireSIPLog(expires string) {
	unlock := logcleanup.LockConfig()
	stop := sc.stopTrace
	state := currentSIPLog()
	if stop == nil || !state.Enabled || state.ExpiresAt != expires {
		unlock()
		return
	}
	if gbconfig.SIPTraceEnabled() { // the wall clock moved backwards
		sc.scheduleSIPLogLocked(expires)
		unlock()
		return
	}
	sc.sipLogTimer = nil
	app.ConfigYml.Set(gbconfig.SIPTraceEnabledConfigKey, false)
	app.ConfigYml.Set(gbconfig.SIPTraceExpiresAtConfigKey, "")
	err := app.ConfigYml.SaveConfig()
	unlock()
	// Even if the disk is full, stop the writer. The previously persisted
	// deadline also prevents a restart from reactivating this session.
	if err != nil {
		logSIPTimerError("save_disabled_state", err)
	}
	if err := stop(); err != nil {
		logSIPTimerError("stop_capture", err)
	}
}

func logSIPTimerError(stage string, err error) {
	if logger := app.BackgroundLog(); logger != nil {
		logger.Error("SIP 日志自动关闭失败", zap.String("event", "gb28181.trace.auto_close_failed"),
			zap.String("stage", stage), zap.Error(err))
	}
}
