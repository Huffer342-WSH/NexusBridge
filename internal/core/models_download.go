package core

// DownloadPreview 表示单个种子发送前的原始标题和可选文件。
type DownloadPreview struct {
	Files         []QBFile `json:"files"`
	InfoHash      string   `json:"info_hash"`
	SiteID        string   `json:"site_id"`
	TorrentID     string   `json:"torrent_id"`
	OriginalTitle string   `json:"original_title"`
}

// ManualDownloadRequest 描述单个种子的手动下载请求。
type ManualDownloadRequest struct {
	Files     []QBFileChange `json:"files,omitempty"`
	InfoHash  string         `json:"info_hash,omitempty"`
	Paused    bool           `json:"paused,omitempty"`
	Category  string         `json:"category,omitempty"`
	SavePath  string         `json:"save_path,omitempty"`
	SiteID    string         `json:"site_id"`
	TorrentID string         `json:"torrent_id"`
}

// DownloadResult 返回 qB 确认的种子哈希和本次添加结果。
type DownloadResult struct {
	Status string `json:"status"`
	QBHash string `json:"qb_hash"`
}
