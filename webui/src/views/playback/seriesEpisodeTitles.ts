import type { SeriesVideo } from '../../types';

/** 按目录去掉剧集文件名中的公共片段，为选集列表提取区分标题。 */
export function analyzeSeriesEpisodeTitles(files: SeriesVideo[]) {
  const result = new Map(files.map((file) => [file.path, file.name]));
  const groups = new Map<string, SeriesVideo[]>();
  for (const file of files) {
    if (!file.episode_label || file.episode_number === undefined) continue;
    const normalized = file.relative_path.replaceAll('\\', '/');
    const separator = normalized.lastIndexOf('/');
    const parent = separator >= 0 ? normalized.slice(0, separator).toLowerCase() : '';
    const key = `${file.directory_path.toLowerCase()}\u0000${parent}`;
    groups.set(key, [...(groups.get(key) ?? []), file]);
  }
  for (const group of groups.values()) {
    if (group.length < 2) continue;
    const sources = group.map((file) => episodeTitleSource(file));
    const outsideTokens = sources.map((source) => source.outside.split(/\s+/).filter(Boolean));
    const prefixLength = commonTokenPrefix(outsideTokens);
    const suffixLength = commonTokenSuffix(outsideTokens, prefixLength);
    const repeatedThreshold = Math.ceil(group.length * 0.7);
    const bracketCounts = new Map<string, number>();
    for (const source of sources) {
      for (const bracket of new Set(source.brackets.map(normalizeTitleFragment).filter(Boolean))) {
        bracketCounts.set(bracket, (bracketCounts.get(bracket) ?? 0) + 1);
      }
    }
    for (const [index, source] of sources.entries()) {
      const end = source.outsideTokens.length - suffixLength;
      const outside = cleanTitleFragment(
        source.outsideTokens.slice(prefixLength, Math.max(prefixLength, end)).join(' '),
      );
      const uniqueBrackets = source.brackets.filter((bracket) => {
        const normalized = normalizeTitleFragment(bracket);
        return (
          normalized && (bracketCounts.get(normalized) ?? 0) < repeatedThreshold && meaningfulTitleFragment(bracket)
        );
      });
      const pieces = [outside, ...uniqueBrackets.map(cleanTitleFragment)].filter(
        (piece, pieceIndex, all) => meaningfulTitleFragment(piece) && all.indexOf(piece) === pieceIndex,
      );
      if (pieces.length) result.set(group[index].path, pieces.join(' · '));
    }
  }
  return result;
}

function episodeTitleSource(file: SeriesVideo) {
  const stem = file.name.replace(/\.[^.]+$/, '');
  const brackets = [...stem.matchAll(/\[([^\]]*)\]|【([^】]*)】/g)].map((match) => match[1] || match[2] || '');
  const outside = removeEpisodeMarker(stem.replace(/\[[^\]]*\]|【[^】]*】/g, ' '), file);
  return {
    outside: outside.replace(/\s+/g, ' ').trim(),
    outsideTokens: outside.replace(/\s+/g, ' ').trim().split(/\s+/).filter(Boolean),
    brackets: brackets.map((bracket) => removeEpisodeMarker(bracket, file)).filter(Boolean),
  };
}

function removeEpisodeMarker(value: string, file: SeriesVideo) {
  const number = file.episode_number;
  if (number === undefined) return value;
  return value
    .replace(/\d+/g, (token) => (Number.parseInt(token, 10) === number ? ' ' : token))
    .replace(/\bv\d+\b/gi, ' ');
}

function commonTokenPrefix(values: string[][]) {
  const shortest = Math.min(...values.map((value) => value.length));
  let length = 0;
  while (
    length < shortest &&
    values.every((value) => value[length].localeCompare(values[0][length], undefined, { sensitivity: 'base' }) === 0)
  ) {
    length++;
  }
  return length;
}

function commonTokenSuffix(values: string[][], prefixLength: number) {
  const shortest = Math.min(...values.map((value) => value.length));
  let length = 0;
  while (
    length < shortest - prefixLength &&
    values.every(
      (value) =>
        value[value.length - 1 - length].localeCompare(values[0][values[0].length - 1 - length], undefined, {
          sensitivity: 'base',
        }) === 0,
    )
  ) {
    length++;
  }
  return length;
}

function normalizeTitleFragment(value: string) {
  return cleanTitleFragment(value).toLocaleLowerCase();
}

function cleanTitleFragment(value: string) {
  return value
    .replace(/^[\s\-_.·:：]+|[\s\-_.·:：]+$/g, '')
    .replace(/\s+/g, ' ')
    .trim();
}

function meaningfulTitleFragment(value: string) {
  const cleaned = cleanTitleFragment(value);
  if (cleaned.length < 2 || !/\p{L}/u.test(cleaned)) return false;
  if (/^[a-f\d]{6,}$/i.test(cleaned.replace(/\s+/g, ''))) return false;
  return !/(?:2160|1080|720|480)[pi]?|web[- ]?dl|webrip|bluray|bdrip|hevc|avc|x26[45]|10bit|aac|flac|srt|ass|chs|cht/i.test(
    cleaned,
  );
}
