"""检查本机任务笔记与项目文档的扫描边界。"""
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch

from scripts import check_docs


class DocumentationScopeTest(TestCase):
    def test_only_project_docs_report_stale_links(self):
        output = check_docs.ROOT / "tests/output"
        output.mkdir(exist_ok=True)
        with TemporaryDirectory(dir=output) as tmp, patch.object(check_docs, "ROOT", Path(tmp)):
            public = ["docs/guide.md", ".agents/tasks/README.md", ".agents/skills/example/SKILL.md"]
            local = [
                "docs/development/environment.local.md",
                ".agents/tasks/active/plan.md",
                ".agents/tasks/archive/history.md",
            ]
            for name in public + local:
                doc = Path(tmp) / name
                doc.parent.mkdir(parents=True, exist_ok=True)
                doc.write_text("[旧入口](missing.md)", encoding="utf-8")

            errors = []
            check_docs.check_links_and_paths(check_docs.collect_docs(), errors)
            self.assertCountEqual(errors, [f"[死链] {name} -> missing.md" for name in public])
