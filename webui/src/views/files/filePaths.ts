// 路径来自服务端，不能按浏览器所在平台拆分。
export function sameDirectory(a: string, b: string) {
  return a === b || (!a.startsWith('/') && a.toLowerCase() === b.toLowerCase());
}

export function directoryName(path: string) {
  return path.split(path.startsWith('/') ? '/' : '\\').at(-1) || path;
}

export function breadcrumbs(path: string) {
  const items = [{ name: '根目录', path: '' }];
  if (!path) return items;
  const root = path.match(/^(?:\/|[a-z]:\\|\\\\[^\\]+\\[^\\]+\\?)/i)?.[0] ?? '';
  if (root) items.push({ name: root, path: root });
  const separator = path.startsWith('/') ? '/' : '\\';
  let current = root;
  for (const name of path.slice(root.length).split(separator).filter(Boolean)) {
    current += (current.endsWith(separator) ? '' : separator) + name;
    items.push({ name, path: current });
  }
  return items;
}
