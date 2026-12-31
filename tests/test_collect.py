from pathlib import Path
import json
import tempfile
import unittest
from unittest.mock import patch

from tools import collect as c
from tools import build

STAMP = "2026-02-01T04:20:00Z"


class CollectTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.report = c.Report("Test", 2026)

    def write(self, name, objects):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        data = b"".join(json.dumps(obj).encode() + b"\n" for obj in objects)
        if name.endswith((".zst", ".zstd")):
            data = c.zstd.ZstdCompressor().compress(data)
        path.write_bytes(data)
        return path

    def test_codex_forks_legacy_and_modern(self):
        def event(typ, p):
            return {"timestamp": STAMP, "type": typ, "payload": p}
        def tokens(n):
            return {"input_tokens": n-5, "output_tokens": 5, "cached_input_tokens": 3,
                    "reasoning_output_tokens": 2, "total_tokens": n}
        def legacy(n, total):
            return event("event_msg", {"type":"token_count", "info":{
                "last_token_usage":tokens(n),"total_token_usage":tokens(total)}})
        ctx = event("turn_context", {"model":"gpt-4o"})
        modern = event("token_usage_record", {
            "response_id":"r1", "model":"gpt-4o", "usage":tokens(11),
            "thread_token_usage":tokens(11)})
        self.write("sessions/rollout-one.jsonl",[ctx, legacy(11,11), legacy(30,41), legacy(30,41)])
        self.write("archived_sessions/rollout-fork.jsonl",[ctx,legacy(11,11),modern,modern,legacy(11,11)])
        c.codex(self.root, self.report)
        self.assertEqual(self.report.totals[("2026-02-01","gpt-4o")],41)

    def test_claude_keeps_complete_usage(self):
        def event(n):
            return {"timestamp":STAMP,"type":"assistant","message":{"id":"m1","model":"claude-test",
                "content":"DO-NOT-EXPORT","usage":{"input_tokens":7,"output_tokens":n,
                "cache_read_input_tokens":8,"cache_creation_input_tokens":6}}}
        self.write("projects/foo/session.jsonl",[event(1),event(40),event(40)])
        c.claude(self.root,self.report)
        self.assertEqual(sum(self.report.totals.values()),61)
        self.assertNotIn("DO-NOT-EXPORT",json.dumps(self.report.export()))

    def test_gemini_cli_and_transcript(self):
        self.write("tmp/foo/chats/session-xyz.json",[{"messages":[
            {"type":"gemini","id":"a","timestamp":STAMP,"model":"gemini-pro",
             "tokens":{"total":21,"cached":5,"input":15,"output":6}}]}])
        self.write("antigravity/brain/id/logs/transcript_full.jsonl",[
            {"model":"gemini-pro","input_tokens":7,"output_tokens":2,"cache_read_tokens":9,"created_at":STAMP},
            {"input_tokens":5,"created_at":STAMP}])
        c.gemini(self.root,self.report)
        self.assertEqual(sum(self.report.totals.values()),39)
        self.assertEqual(self.report.skipped,1)

    def test_harness_stream(self):
        event = {"type":"assistant/message","time":1767225600000,"data":{"stream":[
            {"chunk":{"replayState":{"response":{"responseId":"a","model":"deepseek-v4-pro"}}}},
            {"chunk":{"usage":{"inputTokens":7,"outputTokens":6,"cacheReadTokens":3,"totalTokens":16}}}
        ]}}
        self.write("sessions/message.jsonl",[event,event])
        c.harness(self.root,self.report)
        self.assertEqual(sum(self.report.totals.values()),16)

    @unittest.skipUnless(c.zstd,"Install zstandard to test compressed rollouts")
    def test_compressed(self):
        event = {"timestamp":STAMP,"type":"token_usage_record",
                 "payload":{"response_id":"r1","model":"test","usage":{"total_tokens":10}}}
        self.write("sessions/rollout-xyz.jsonl.zst",[event])
        c.codex(self.root,self.report)
        self.assertEqual(sum(self.report.totals.values()),10)

    def test_utc_boundary(self):
        self.report.add("2026-01-01T01:00:00+08:00","x",12)
        self.report.add("2027-01-01T01:00:00+08:00","x",7)
        self.assertEqual(self.report.totals,{("2026-12-31","x"):7})

    def test_offline_build(self):
        self.assertIn("const preset=null;",build.bundle())
        self.assertNotIn('src="assets/',build.bundle())
        self.assertNotIn('abc</script>',build.bundle({"title":"abc</script>"}))

    def test_private_csv_headers(self):
        path = self.root / 'models.csv'
        for header in ('model,tokens', 'Model,Tokens', '模型,Tokens'):
            with self.subTest(header=header):
                path.write_text(header + '\nalpha,123\n', encoding='utf-8-sig')
                data = build.personal_data(path, 2026, 'alpha')
                self.assertEqual(data["title"], "2026 annual summary")
                self.assertEqual(data["csv"], "model,tokens\nalpha,123")
        path.write_text('model,cost\nalpha,123\n', encoding='utf-8')
        with self.assertRaisesRegex(ValueError, 'model,tokens'):
            build.personal_data(path, 2026, None)

    def test_one_click_report(self):
        event = {"timestamp":STAMP,"type":"token_usage_record", "secret":"PROMPT_MUST_STAY_LOCAL",
                 "payload":{"response_id":"r1","model":"test","usage":{"total_tokens":13}}}
        self.write(".codex/sessions/rollout-xyz.jsonl",[event])
        dest = self.root / "private.json"
        args = ["collect.py","--open","--year","2026","--home",str(self.root),
                "--apps","codex","-o",str(dest)]
        with patch("sys.argv",args), patch.object(c.webbrowser,"open") as launch:
            c.main()
            launch.assert_called_once_with(dest.with_suffix(".html").resolve().as_uri())
        report = dest.with_suffix(".html").read_text("utf-8")
        self.assertIn('"collected":',report)
        self.assertNotIn("PROMPT_MUST_STAY_LOCAL",report)
        self.assertNotIn("PROMPT_MUST_STAY_LOCAL",dest.read_text("utf-8"))


if __name__ == "__main__":
    unittest.main()
