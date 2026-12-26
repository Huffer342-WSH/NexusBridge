import type { PlaybackSubtitle } from '../../types';

function locale(tag: string) {
  try {
    return new Intl.Locale(tag.replaceAll('_', '-'));
  } catch {
    return undefined;
  }
}

// MKV 常用三字母语言码，简繁信息也可能只写在轨道名称中。
function trackLocale(track: PlaybackSubtitle) {
  const parsed = locale(track.language ?? '');
  if (parsed?.language && parsed.language !== 'zh' && parsed.language !== 'und') return parsed;
  if (parsed?.script || parsed?.region) return parsed;
  if (/繁[體体]|繁中|cht|traditional/i.test(track.label)) return locale('zh-Hant');
  if (/简[体體]|簡[体體]|简中|簡中|chs|simplified/i.test(track.label)) return locale('zh-Hans');
  return parsed;
}

function languageMatch(tracks: PlaybackSubtitle[]) {
  const candidates = tracks.map((track) => ({ track, tag: trackLocale(track) }));
  for (const language of navigator.languages.length ? navigator.languages : [navigator.language]) {
    const preferred = locale(language)?.maximize();
    if (!preferred) continue;
    let best: PlaybackSubtitle | undefined;
    let bestScore = -1;
    for (const { track, tag } of candidates) {
      if (!tag || tag.language !== preferred.language) continue;
      const script = tag.script ?? (tag.region ? tag.maximize().script : undefined);
      const score =
        (script === preferred.script ? 8 : script ? 0 : 4) +
        (tag.region === preferred.region ? 2 : 0) +
        Number(track.default);
      if (score > bestScore) {
        best = track;
        bestScore = score;
      }
    }
    if (best) return best;
  }
}

function trackKey(track?: PlaybackSubtitle) {
  if (!track) return 'off';
  return JSON.stringify([track.track_id, track.language, track.label, track.codec]);
}

export function subtitlePreference(key: string | undefined, tracks: PlaybackSubtitle[]) {
  const fallback = () => tracks.find((track) => track.forced) ?? tracks.find((track) => track.default) ?? tracks[0];
  const storageKey = 'nexusbridge.subtitle.v1:' + key;
  function initial() {
    if (!key || !tracks.length) return fallback();
    let saved: string | null = null;
    try {
      saved = localStorage.getItem(storageKey);
    } catch {
      // 隐私模式可能禁用存储，仍按浏览器语言选择。
    }
    if (saved === 'off') return undefined;
    return tracks.find((track) => trackKey(track) === saved) ?? languageMatch(tracks) ?? fallback();
  }
  function remember(track?: PlaybackSubtitle) {
    if (!key || !tracks.length) return;
    try {
      localStorage.setItem(storageKey, trackKey(track));
    } catch {
      // 存储不可用或已满时仍允许切换字幕。
    }
  }
  return { selected: initial(), remember };
}
