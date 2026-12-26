"""静态检查文档与代码的一致性：路由/OpenAPI、SQLite 表与版本、前端路由、代码路径及 Markdown 链接。"""
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[1]
IGNORED_PARTS = {".git", "node_modules", "dist", "bin", "reference", ".pnpm-store", "tests"}
IGNORED_FILES = {"environment.local.md"}
# 允许出现在文档示例中的运行期/生成期路径前缀
GENERATED_OR_RUNTIME_PREFIXES = (
    "data/config.json",
    "data/sites/",
    "dist/",
    "bin/",
    "webui/dist",
    "webui/src/generated/",
    "webui/playwright-report",
    "webui/test-results",
    "tests/output",
    "tests/config.local.json",
    "tests/TEST_ENV.md",
)


def collect_docs():
    # 本机任务笔记保留历史路径，只检查随仓库维护的协作说明和技能。
    entries = ("AGENTS.md", "README.md", "docker/README.md", ".agents/tasks/README.md")
    files = [ROOT / name for name in entries if (ROOT / name).is_file()]
    for folder in (ROOT / "docs", ROOT / ".agents/skills"):
        for p in sorted(folder.rglob("*.md")):
            if p.name in IGNORED_FILES:
                continue
            if any(part in IGNORED_PARTS for part in p.relative_to(ROOT).parts):
                continue
            files.append(p)
    return files


def extract_headings(md_path: Path):
    hs = set()
    for line in md_path.read_text(encoding="utf-8").splitlines():
        m = re.match(r"^#{1,6}\s+(.*)$", line)
        if not m:
            continue
        raw = m.group(1).strip()
        slug = re.sub(r"[^\w\u4e00-\u9fff\s-]", "", raw.lower()).strip()
        slug = re.sub(r"\s+", "-", slug)
        hs.add(slug)
        hs.add(raw)
    return hs


def check_routes(errors):
    server_src = (ROOT / "internal/server/server.go").read_text(encoding="utf-8")
    server_routes = {
        (m.group(1).upper(), m.group(2))
        for m in re.finditer(r'r\.(Get|Post|Put|Delete|Head)\("(/api[^"]+)"', server_src)
    }

    openapi_src = (ROOT / "docs/api/openapi.yaml").read_text(encoding="utf-8")
    openapi_routes = set()
    cur_path = None
    for line in openapi_src.splitlines():
        m_p = re.match(r"^  (/api[^:]+):", line)
        if m_p:
            cur_path = m_p.group(1)
        elif cur_path:
            m_m = re.match(r"^    (get|post|put|delete|head):", line)
            if m_m:
                openapi_routes.add((m_m.group(1).upper(), cur_path))

    for method, path in sorted(server_routes - openapi_routes):
        errors.append(f"[OpenAPI 缺失] server.go 已注册但 docs/api/openapi.yaml 缺失: {method} {path}")
    for method, path in sorted(openapi_routes - server_routes):
        errors.append(f"[OpenAPI 冗余] docs/api/openapi.yaml 存在但 server.go 未注册: {method} {path}")

    api_md = (ROOT / "docs/api.md").read_text(encoding="utf-8")
    api_md_paths = set(re.findall(r"(?<![A-Za-z0-9_.-])(/api/[A-Za-z0-9_{}/-]+)", api_md))
    server_paths = {p for _, p in server_routes}
    for path in sorted(server_paths - api_md_paths):
        errors.append(f"[api.md 缺失] server.go 路径未在 docs/api.md 列出: {path}")
    for path in sorted(api_md_paths - server_paths):
        errors.append(f"[api.md 过期] docs/api.md 包含不存在的路径: {path}")


def check_storage(errors):
    schema_src = (ROOT / "internal/storage/schema.go").read_text(encoding="utf-8")
    tables = sorted(set(re.findall(r"CREATE (?:VIRTUAL )?TABLE IF NOT EXISTS (\w+)", schema_src)))
    storage_md = (ROOT / "docs/storage.md").read_text(encoding="utf-8")
    for table in tables:
        if f"`{table}`" not in storage_md:
            errors.append(f"[storage.md 缺失] schema.go 表未在 docs/storage.md 记录: {table}")

    sqlite_src = (ROOT / "internal/storage/sqlite.go").read_text(encoding="utf-8")
    for const_name, label in (("metadataSchemaVersion", "NXBR"), ("derivedIndexSchemaVersion", "NXBI")):
        m = re.search(rf"{const_name}\s*=\s*(\d+)", sqlite_src)
        if m:
            ver = m.group(1)
            if not re.search(rf"`{label}`\s*\|\s*`{ver}`", storage_md):
                errors.append(f"[storage.md 版本漂移] {label} 的 user_version 应为 {ver}")


def check_frontend_routes(errors):
    router_src = (ROOT / "webui/src/router.ts").read_text(encoding="utf-8")
    frontend_md = (ROOT / "docs/frontend.md").read_text(encoding="utf-8")
    for m in re.finditer(r"path:\s*'(/[^']*)'", router_src):
        route = m.group(1)
        if route in ("/", "/series", "/settings") or "pathMatch" in route:
            continue
        if route not in frontend_md:
            errors.append(f"[frontend.md 缺失] router.ts 路由未在 docs/frontend.md 列出: {route}")


def check_links_and_paths(docs, errors):
    code_path_re = re.compile(r"`((?:internal|cmd|desktop|webui|scripts|docker|tests|data)/[A-Za-z0-9_./-]+)`")
    heading_cache = {}

    for doc in docs:
        rel = doc.relative_to(ROOT).as_posix()
        text = doc.read_text(encoding="utf-8")

        for m in re.finditer(r"\[[^\]]+\]\(([^)]+)\)", text):
            link = m.group(1).strip()
            if link.startswith(("http://", "https://", "mailto:", "#")):
                continue
            path_part, _, anchor = link.partition("#")
            target = (doc.parent / path_part).resolve()
            if not target.exists():
                errors.append(f"[死链] {rel} -> {link}")
            elif anchor and target.is_file() and target.suffix == ".md":
                hs = heading_cache.setdefault(target, extract_headings(target))
                if anchor not in hs and anchor.lower() not in hs:
                    errors.append(f"[无效锚点] {rel} -> {link}")

        for idx, line in enumerate(text.splitlines(), 1):
            for m in code_path_re.finditer(line):
                ref = m.group(1).rstrip("/")
                if any(ch in ref for ch in ("*", "<", ">", "{", "}", "...")):
                    continue
                if ref.startswith(GENERATED_OR_RUNTIME_PREFIXES):
                    continue
                if not (ROOT / ref).exists():
                    errors.append(f"[过期代码路径] {rel}:L{idx} -> `{ref}`")


def main():
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8", errors="replace")
    docs = collect_docs()
    errors = []
    check_routes(errors)
    check_storage(errors)
    check_frontend_routes(errors)
    check_links_and_paths(docs, errors)

    if errors:
        print(f"文档一致性检查失败（共 {len(errors)} 项）：", file=sys.stderr)
        for item in errors:
            print(f"  - {item}", file=sys.stderr)
        return 1
    print(f"文档一致性检查通过（扫描 {len(docs)} 份 Markdown，路由/Schema/前端路由/路径/链接全部一致）。")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
