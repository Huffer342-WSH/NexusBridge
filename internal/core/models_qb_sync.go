package core

// QBSyncResult 汇总一次 qBittorrent 全量同步结果。
type QBSyncResult struct {
	TorrentMatched int `json:"torrent_matched,omitempty"`
	TorrentUpdated int `json:"torrent_updated,omitempty"`
	TorrentRemoved int `json:"torrent_removed,omitempty"`
	DetailFailed   int `json:"detail_failed,omitempty"`
}

// QBTorrentUpdate 表示增量同步后需要更新的单个本地种子状态。
type QBTorrentUpdate struct {
	SiteID    string          `json:"site_id"`
	TorrentID string          `json:"torrent_id"`
	QBStatus  QBTorrentStatus `json:"qb_status"`
}

// QBPollResult 表示一次 qB sync/maindata 增量同步结果。
type QBPollResult struct {
	VideoRevision int               `json:"video_revision"`
	RID           int               `json:"rid"`
	FullUpdate    bool              `json:"full_update"`
	Connected     bool              `json:"connected"`
	Updated       int               `json:"updated"`
	Removed       int               `json:"removed"`
	Updates       []QBTorrentUpdate `json:"updates"`
}
