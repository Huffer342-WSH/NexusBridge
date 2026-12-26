package core

import (
	"strconv"
	"time"

	"nexusbridge/internal/parser"
	"nexusbridge/internal/storage"
)

func recordFromParser(entry parser.TorrentEntry, sourceOrder int) storage.TorrentRecord {
	return storage.TorrentRecord{
		SiteID:             entry.SiteID,
		TorrentID:          strconv.Itoa(entry.ID),
		Title:              entry.Title,
		Category:           entry.Category,
		CategoryQuery:      entry.CategoryQuery,
		DetailURL:          entry.DetailURL,
		DownloadURL:        entry.DownloadURL,
		CoverURL:           entry.CoverURL,
		Tags:               entry.Tags,
		TagIDs:             entry.TagIDs,
		Promotion:          entry.Promotion,
		PromotionClass:     entry.PromotionClass,
		PromotionEndsAt:    entry.PromotionEndsAt,
		PromotionRemaining: entry.PromotionRemaining,
		Subtitle:           entry.Subtitle,
		Description:        entry.Description,
		SizeText:           entry.SizeText,
		SizeBytes:          entry.SizeBytes,
		Seeders:            entry.Seeders,
		Leechers:           entry.Leechers,
		Snatches:           entry.Snatches,
		Comments:           entry.Comments,
		PublishedAt:        entry.PublishedAt,
		PublishedText:      entry.PublishedText,
		StickyLevel:        entry.StickyLevel,
		Bookmarked:         entry.Bookmarked,
		SourceOrder:        sourceOrder,
	}
}

func torrentFromRecord(record storage.TorrentRecord) Torrent {
	var published *time.Time
	if record.PublishedAt != "" {
		if parsed, err := time.ParseInLocation("2006-01-02 15:04:05", record.PublishedAt, time.Local); err == nil {
			published = &parsed
		}
	}
	return Torrent{
		ID:                record.TorrentID,
		SiteID:            record.SiteID,
		Category:          record.Category,
		CategoryQuery:     record.CategoryQuery,
		Title:             record.Title,
		DetailURL:         record.DetailURL,
		DownloadURL:       record.DownloadURL,
		CoverURL:          record.CoverURL,
		Tags:              record.Tags,
		TagIDs:            record.TagIDs,
		Description:       record.Description,
		DetailTitle:       record.DetailTitle,
		Subtitle:          record.Subtitle,
		ProductURL:        record.ProductURL,
		DetailInfoHash:    record.DetailInfoHash,
		DetailDescription: record.DetailDescription,
		DetailRawText:     record.DetailRawText,
		DetailFetchedAt:   record.DetailFetchedAt,
		SizeBytes:         record.SizeBytes,
		Seeders:           record.Seeders,
		Leechers:          record.Leechers,
		Snatches:          record.Snatches,
		Comments:          record.Comments,
		Promotion:         record.Promotion,
		PromotionClass:    record.PromotionClass,
		PromotionEndsAt:   record.PromotionEndsAt,
		PublishedAt:       published,
		PublishedText:     record.PublishedText,
		FirstSeenAt:       record.FirstSeenAt,
		LastSeenAt:        record.LastSeenAt,
		SourceOrder:       record.SourceOrder,
		StickyLevel:       record.StickyLevel,
	}
}
