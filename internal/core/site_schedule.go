package core

import (
	"context"
	"fmt"
	"time"

	"nexusbridge/internal/storage"
)

const (
	defaultSiteScheduleIntervalSeconds = 15 * 60
	minSiteScheduleIntervalSeconds     = 60
	maxSiteScheduleIntervalSeconds     = 24 * 60 * 60
)

// GetSiteSchedule 返回站点周期配置，未保存时返回关闭的默认值。
func (a *App) GetSiteSchedule(ctx context.Context, siteID string) (SiteSchedule, error) {
	if _, err := a.findSite(siteID); err != nil {
		return SiteSchedule{}, err
	}
	record, ok, err := a.store.GetSiteSchedule(ctx, siteID)
	if err != nil {
		return SiteSchedule{}, err
	}
	if !ok {
		return SiteSchedule{SiteID: siteID, IntervalSeconds: defaultSiteScheduleIntervalSeconds}, nil
	}
	return siteScheduleFromRecord(record), nil
}

// SaveSiteSchedule 保存站点周期并唤醒后台调度器。
func (a *App) SaveSiteSchedule(ctx context.Context, schedule SiteSchedule) (SiteSchedule, error) {
	if _, err := a.findSite(schedule.SiteID); err != nil {
		return SiteSchedule{}, err
	}
	if schedule.IntervalSeconds == 0 {
		schedule.IntervalSeconds = defaultSiteScheduleIntervalSeconds
	}
	if schedule.IntervalSeconds < minSiteScheduleIntervalSeconds || schedule.IntervalSeconds > maxSiteScheduleIntervalSeconds {
		return SiteSchedule{}, fmt.Errorf("site schedule interval_seconds must be between 60 and 86400")
	}
	if schedule.IntervalSeconds%60 != 0 {
		return SiteSchedule{}, fmt.Errorf("site schedule interval_seconds must use whole-minute increments")
	}
	record := storage.SiteScheduleRecord{
		SiteID: schedule.SiteID, Enabled: schedule.Enabled, IntervalMinutes: schedule.IntervalSeconds / 60,
	}
	if schedule.Enabled {
		record.NextRunAt = time.Now().Add(time.Duration(schedule.IntervalSeconds) * time.Second)
	}
	if err := a.store.SaveSiteSchedule(ctx, record); err != nil {
		return SiteSchedule{}, err
	}
	a.wakeAutomation()
	return a.GetSiteSchedule(ctx, schedule.SiteID)
}

func siteScheduleFromRecord(record storage.SiteScheduleRecord) SiteSchedule {
	result := SiteSchedule{SiteID: record.SiteID, Enabled: record.Enabled, IntervalSeconds: record.IntervalMinutes * 60,
		LastError: record.LastError, UpdatedAt: record.UpdatedAt}
	if !record.LastRunAt.IsZero() {
		value := record.LastRunAt
		result.LastRunAt = &value
	}
	if record.Enabled && !record.NextRunAt.IsZero() {
		value := record.NextRunAt
		result.NextRunAt = &value
	}
	return result
}
