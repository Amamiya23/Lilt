"""Validate the PR description from the GitHub event, without executing PR code."""

import json
import os
import re
from pathlib import Path


TEMPLATE = Path(__file__).resolve().parents[1] / "pull_request_template.md"


def sections(body):
    body = re.sub(r"<!--.*?-->", "", body, flags=re.DOTALL)
    parts = re.split(r"^##[ \t]+(.+)$", body, flags=re.MULTILINE)
    return {title.strip(): text.strip() for title, text in zip(parts[1::2], parts[2::2])}


def fields(text):
    # Split top-level items so commands can span lines or use a nested list.
    values = {}
    for item in re.split(r"(?m)^[-+*][ \t]+", text)[1:]:
        match = re.match(r"([^：:\r\n]+)[：:](.*)", item, re.DOTALL)
        if match:
            values[match[1].strip()] = match[2].strip()
    return values


def validate(body):
    template = sections(TEMPLATE.read_text(encoding="utf-8"))
    actual = sections(body)
    errors = []
    for title in template:
        if not actual.get(title):
            errors.append(f"请补充「## {title}」章节及内容。")

    if actual.get("验证方式"):
        verification = fields(actual["验证方式"])
        for label in ("测试环境与命令", "验证结果"):
            if not verification.get(label):
                errors.append(f"请填写「{label}」。")

    disclosure = actual.get("AI 使用声明")
    if disclosure:
        ai = fields(disclosure)
        tools = ai.get("工具与模型")
        if not tools:
            errors.append("请填写「工具与模型」，未使用 AI 请填「无」。")
        elif tools != "无" and not ai.get("用途"):
            errors.append("使用 AI 时请填写「用途」。")

        confirmation = next(
            line.removeprefix("- [ ] ")
            for line in template["AI 使用声明"].splitlines()
            if line.startswith("- [ ] ")
        )
        if not re.search(rf"(?m)^- \[[xX]\][ \t]+{re.escape(confirmation)}[ \t]*\r?$", disclosure):
            errors.append("请保留并勾选模板中的逐行阅读确认项。")
    return errors


if __name__ == "__main__":
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8"))
    errors = validate(event["pull_request"]["body"] or "")
    for error in errors:
        print(f"::error::{error}")
    raise SystemExit(1 if errors else 0)
