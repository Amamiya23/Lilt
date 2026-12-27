import unittest

from check_pr_template import TEMPLATE, validate


EMPTY = TEMPLATE.read_text(encoding="utf-8")
FILLED = (
    EMPTY.replace("## 背景与问题", "## 背景与问题\n切歌后封面未刷新。")
    .replace("## 改动与取舍", "## 改动与取舍\n只刷新当前歌曲的封面。")
    .replace("测试环境与命令：", "测试环境与命令：\n  - Windows，go test ./internal/app")
    .replace("验证结果：", "验证结果: 通过")
    .replace("工具与模型：", "工具与模型：无")
    .replace("- [ ]", "- [x]")
)


class TemplateTest(unittest.TestCase):
    # 保留提示注释、使用多行命令或 Windows 换行均可通过。
    def test_filled_template(self):
        self.assertEqual(validate(FILLED.replace("\n", "\r\n")), [])

    # 空白正文、未填写的模板和自定义章节不能代替必填内容。
    def test_missing_content(self):
        for body in ("", EMPTY, "## 变更概述\n修改封面\n## 验证情况\n通过"):
            with self.subTest(body=body):
                self.assertTrue(validate(body))
        for value in (
            "切歌后封面未刷新。",
            "只刷新当前歌曲的封面。",
            "  - Windows，go test ./internal/app",
            "通过",
        ):
            with self.subTest(value=value):
                self.assertTrue(validate(FILLED.replace(value, "")))

    # 只有明确声明未使用 AI 时才可省略用途。
    def test_ai_usage(self):
        self.assertTrue(validate(FILLED.replace("：无", "：")))
        used = FILLED.replace("：无", "：Codex（GPT-5）")
        self.assertTrue(validate(used))
        self.assertEqual(validate(used.replace("用途：", "用途：编写测试")), [])

    # 其他已勾选的事项不能替代逐行阅读确认。
    def test_confirmation(self):
        self.assertEqual(validate(FILLED.replace("[x]", "[X]")), [])
        self.assertTrue(validate(FILLED.replace("[x]", "[ ]")))
        self.assertTrue(validate(FILLED.replace("[x]", "[x] 其他事项\n- [ ]")))
