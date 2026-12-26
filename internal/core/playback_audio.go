package core

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// 限制同时运行的音频解码任务，避免快速拖动或多窗口耗尽资源。
var playbackAudioSlots = make(chan struct{}, 2)

// PlaybackAudio 按视频时间提取最多 12 秒立体声，保留音轨起始静音与时间戳间隙。
func (a *App) PlaybackAudio(ctx context.Context, source PlaybackSource, startMS int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	select {
	case playbackAudioSlots <- struct{}{}:
		defer func() { <-playbackAudioSlots }()
	case <-ctx.Done():
		return nil, ErrPlaybackUnavailable
	}
	tracks, index := inspectMKV(ctx, source.Path, nil)
	if tracks.CompatAudioCodec == "" || startMS < 0 {
		return nil, ErrPlaybackNotFound
	}
	ffmpeg := strings.TrimSpace(a.cfg.VideoThumbnail.FFmpegPath)
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-f", "matroska",
		"-ss", fmt.Sprintf("%d.%03d", startMS/1000, startMS%1000), "-i", source.Path,
		"-map", fmt.Sprintf("0:a:%d", index), "-t", "12", "-af", "aresample=48000:async=1:first_pts=0",
		"-ac", "2", "-c:a", "pcm_s16le", "-f", "wav", "pipe:1")
	data, err := cmd.Output()
	if err != nil || len(data) <= 78 {
		return nil, fmt.Errorf("%w: 无法提取兼容音频，请检查 FFmpeg 与音轨", ErrPlaybackUnavailable)
	}
	return data, nil
}
