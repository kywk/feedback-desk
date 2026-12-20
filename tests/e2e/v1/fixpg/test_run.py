import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import run


def event(action, name=None, output=""):
    return json.dumps(dict(Action=action, Test=name, Output=output))


class IndexTests(unittest.TestCase):
    def simulate(self, suite, raw, code=0, stop_error=False, success=False):
        def command(*args, **kwargs):
            if args[:2] == ("go", "test"):
                if code:
                    raise subprocess.CalledProcessError(code, args, raw, "secret-stderr")
                return raw
            if args[:2] == ("docker", "stop") and stop_error:
                raise subprocess.CalledProcessError(9, args)
            if args[:2] == ("docker", "inspect"):
                return "exited" if "Status" in args[3] else "volume"
            if "psql" in args:
                return "160011\n1|t"
            if args[:2] == ("docker", "port"):
                return "127.0.0.1:45678"
            return "synthetic"

        with tempfile.TemporaryDirectory() as directory, patch.dict(os.environ), \
                patch.object(run, "command", side_effect=command) as calls, \
                patch("tempfile.mkdtemp", return_value=directory), \
                patch("sys.argv", ["run.py", suite]), patch("builtins.print", wraps=print) as prints:
            if success:
                run.main()
            else:
                with self.assertRaises(SystemExit):
                    run.main()
            calls.assert_any_call("docker", "stop", "synthetic")
            self.assertEqual(sum(c.args[:2] == ("go", "test") for c in calls.call_args_list), 1)
            self.assertNotIn("secret", str(prints.call_args_list))
            data = Path(directory, "index.jsonl").read_text()
            self.assertNotIn("secret", data)
            return json.loads(data)

    def test_review_stops_group_and_filters_output(self):
        name = "TestT21Delivery/blocked"
        secret = "postgres://user:secret@secret.invalid/db"
        raw = "\n".join([
            secret, "[]", event("fail", [secret]), event(secret, name),
            event("fail", name + "/" + secret), event("fail", "TestT21"),
            event("output", name, "        delivery_test.go:52: " + secret),
            event("output", name, "    secret_test.go:23: " + secret),
            event("output", name, "    delivery_test.go:99999: " + secret),
            event("fail", name, secret), event("fail"), "{",
        ])
        row = self.simulate("t21", raw, 7)
        self.assertEqual(row["exit"], 7)
        self.assertTrue(row["stopped"])
        self.assertEqual(row["events"], [
            dict(action="fail", test=name, file="delivery_test.go", line=52),
            dict(action="fail")])

    def test_delivery_stop_failure_preserves_exit(self):
        row = self.simulate("delivery", event("fail", "TestT21Receipt"), 2, stop_error=True)
        self.assertEqual(row["events"], [dict(action="fail", test="TestT21Receipt")])
        self.assertFalse(row["stopped"])
        self.assertEqual(row["exit"], 2)

    def test_untrusted_only(self):
        raw = "secret\n" + event("fail", "TestT21/secret") + "\n" + event("secret")
        row = self.simulate("delivery", raw, 1)
        self.assertEqual(row["exit"], 1)
        self.assertNotIn("events", row)

    def test_diagnostic_failure(self):
        with patch.object(run, "failure_events", side_effect=ValueError("secret")):
            row = self.simulate("review", "secret", 3)
        self.assertEqual(row["exit"], 3)
        self.assertNotIn("events", row)

    def test_skip(self):
        row = self.simulate("delivery", event("skip", "TestT21"))
        self.assertEqual(row["error"], "skip")
        self.assertTrue(row["stopped"])

    def test_success(self):
        names = [None, "TestT21", "TestT21Receipt"]
        names.extend("TestT21/" + child for child in run.CHILDREN["TestT21"].split())
        row = self.simulate("delivery", "\n".join(event("pass", n) for n in names), success=True)
        self.assertEqual(row["stage"], "complete")
        self.assertEqual(row["passed"], len(names) - 1)
        self.assertTrue(row["stopped"])
        self.assertNotIn("events", row)
