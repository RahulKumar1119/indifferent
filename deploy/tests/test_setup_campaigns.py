"""Tests for deploy/setup-campaigns.sh against a stand-in for the aws command.
Nothing here touches AWS.

    python3 -m unittest deploy/tests/test_setup_campaigns.py -v

The stand-in (written to a temporary directory by each test) models only the
calls this script makes, in the shape of the --query each one uses, and fails on
any other call. It keeps the account's state in a JSON "world" so that a second
run sees what the first one made. The real `go build` runs; `zip` is stubbed.

What this does not prove: that AWS accepts these exact parameters. The dry run
is read-only so that it can be the first check against the real account.
"""
import json
import os
import shutil
import subprocess
import tempfile
import unittest

DEPLOY = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SCRIPT = os.path.join(DEPLOY, "setup-campaigns.sh")
ACCOUNT = "123456789012"
FUNCTION = "indifferent-fun-campaigns"

FAKE_AWS = r'''#!/usr/bin/env python3
import json, os, sys

WORLD, CALLS = os.environ["FAKE_WORLD"], os.environ["FAKE_CALLS"]
argv = sys.argv[1:]
service, op = argv[0], argv[1] if len(argv) > 1 else ""
w = json.load(open(WORLD))

READ = {("sts", "get-caller-identity"), ("sesv2", "get-email-identity"), ("sesv2", "get-account"),
        ("sns", "get-topic-attributes"), ("dynamodb", "describe-table"), ("dynamodb", "describe-time-to-live"),
        ("dynamodb", "describe-continuous-backups"), ("sesv2", "get-configuration-set"),
        ("sesv2", "get-configuration-set-event-destinations"), ("iam", "get-role"), ("lambda", "get-function"),
        ("lambda", "get-function-configuration"), ("lambda", "get-policy")}
WRITE = {("dynamodb", "create-table"), ("dynamodb", "wait"), ("dynamodb", "update-time-to-live"),
         ("dynamodb", "update-continuous-backups"), ("sesv2", "create-configuration-set"),
         ("sesv2", "create-configuration-set-event-destination"), ("sesv2", "update-configuration-set-event-destination"),
         ("cloudwatch", "put-metric-alarm"), ("iam", "create-role"), ("iam", "attach-role-policy"),
         ("iam", "put-role-policy"), ("lambda", "create-function"), ("lambda", "update-function-code"),
         ("lambda", "wait"), ("lambda", "update-function-configuration"), ("lambda", "put-function-concurrency"),
         ("logs", "create-log-group"), ("logs", "put-retention-policy"), ("events", "put-rule"),
         ("lambda", "add-permission"), ("events", "put-targets"), ("lambda", "invoke")}

def flag(name):
    return argv[argv.index(name) + 1] if name in argv else None

def file_arg(v):
    return open(v[len("file://"):]).read() if v and v.startswith("file://") else v

def save():
    json.dump(w, open(WORLD, "w"))

def notfound():
    sys.stderr.write("An error occurred (ResourceNotFoundException): not found\n")
    sys.exit(254)

known = (service, op) in READ or (service, op) in WRITE
with open(CALLS, "a") as f:
    f.write(json.dumps({"call": [service, op], "argv": argv, "mutating": (service, op) in WRITE, "unknown": not known}) + "\n")
if not known:
    sys.stderr.write("fake aws: unhandled call %s\n" % argv)
    sys.exit(255)

if (service, op) == ("sts", "get-caller-identity"):
    print(w["account"])
elif (service, op) == ("sesv2", "get-email-identity"):
    print("True" if w.get("identity_verified", True) else "False")
elif (service, op) == ("sesv2", "get-account"):
    a = w["ses_account"]
    print("\t".join(str(a[k]) for k in ("production", "max24", "rate", "sent24", "enabled")))
elif (service, op) == ("sns", "get-topic-attributes"):
    if not w.get("topic", True):
        notfound()
    print("{}")
elif (service, op) == ("dynamodb", "describe-table"):
    t = w.get("table")
    if not t:
        notfound()
    print("due-index" if "query" not in " ".join(argv).lower() or t.get("index", True) else "None")
elif (service, op) == ("dynamodb", "create-table"):
    w["table"] = {"index": "due-index" in " ".join(argv), "deletion_protection": "--deletion-protection-enabled" in argv}
    save(); print("CREATING")
elif (service, op) == ("dynamodb", "describe-time-to-live"):
    print(w.get("ttl", "DISABLED"))
elif (service, op) == ("dynamodb", "update-time-to-live"):
    w["ttl"] = "ENABLED"; save()
elif (service, op) == ("dynamodb", "describe-continuous-backups"):
    print(w.get("pitr", "DISABLED"))
elif (service, op) == ("dynamodb", "update-continuous-backups"):
    w["pitr"] = "ENABLED"; save()
elif (service, op) == ("sesv2", "get-configuration-set"):
    if not w.get("config_set"):
        notfound()
elif (service, op) == ("sesv2", "create-configuration-set"):
    w["config_set"] = {"suppression": flag("--suppression-options")}; save()
elif (service, op) == ("sesv2", "get-configuration-set-event-destinations"):
    if not w.get("config_set"):
        notfound()
    print(w.get("destination_name", "None"))
elif op in ("create-configuration-set-event-destination", "update-configuration-set-event-destination"):
    w["destination_name"] = flag("--event-destination-name")
    w["destination"] = json.loads(file_arg(flag("--event-destination"))); save()
elif (service, op) == ("cloudwatch", "put-metric-alarm"):
    w.setdefault("alarms", {})[flag("--alarm-name")] = {"metric": flag("--metric-name"), "actions": flag("--alarm-actions")}
    save()
elif (service, op) == ("iam", "get-role"):
    if not w.get("role"):
        sys.stderr.write("An error occurred (NoSuchEntity)\n"); sys.exit(254)
elif (service, op) == ("iam", "create-role"):
    w["role"] = {"trust": json.loads(file_arg(flag("--assume-role-policy-document")))}; save()
    print("arn:aws:iam::%s:role/%s" % (w["account"], flag("--role-name")))
elif (service, op) == ("iam", "put-role-policy"):
    w.setdefault("role", {})["policy"] = json.loads(file_arg(flag("--policy-document"))); save()
elif (service, op) == ("lambda", "get-function"):
    if not w.get("function"):
        notfound()
elif (service, op) == ("lambda", "get-function-configuration"):
    if not w.get("function"):
        notfound()
    q = flag("--query")
    print(w["function"]["env"].get(q.rsplit(".", 1)[1], "None"))
elif (service, op) == ("lambda", "create-function"):
    w["function"] = {"env": json.loads(flag("--environment"))["Variables"], "timeout": flag("--timeout")}; save()
    print("arn")
elif (service, op) == ("lambda", "update-function-configuration"):
    w["function"]["env"] = json.loads(flag("--environment"))["Variables"]; save()
elif (service, op) == ("lambda", "put-function-concurrency"):
    w["function"]["concurrency"] = flag("--reserved-concurrent-executions"); save()
elif (service, op) == ("lambda", "get-policy"):
    if not w.get("permission"):
        notfound()
    print(json.dumps({"Statement": [{"Condition": {"ArnLike": {"AWS:SourceArn": w["permission"]}}}]}))
elif (service, op) == ("lambda", "add-permission"):
    w["permission"] = flag("--source-arn"); save()
elif (service, op) == ("events", "put-rule"):
    w["rule"] = {"schedule": flag("--schedule-expression"), "state": flag("--state")}; save()
elif (service, op) == ("events", "put-targets"):
    w["targets"] = flag("--targets"); save()
elif (service, op) == ("lambda", "invoke"):
    mode = w["function"]["env"]["CAMPAIGNS_MODE"]
    mode = mode if mode in ("allowlist", "live") else "off"
    open(argv[-1], "w").write(json.dumps({"mode": mode, "due": 0}, separators=(",", ":")))
'''


def empty_account(**over):
    w = {"account": ACCOUNT, "ses_account": {"production": "True", "max24": 50000.0, "rate": 14.0, "sent24": 3.0, "enabled": "True"}}
    w.update(over)
    return w


class Result:
    def __init__(self, rc, out, err, calls, world):
        self.rc, self.out, self.err, self.calls, self.world = rc, out, err, calls, world
        self.text = out + err

    def mutating(self):
        return [c["call"] for c in self.calls if c["mutating"]]


class Campaigns(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp(prefix="campaigns-test-")
        self.addCleanup(shutil.rmtree, self.dir, True)
        bin_dir = os.path.join(self.dir, "bin")
        os.mkdir(bin_dir)
        with open(os.path.join(bin_dir, "aws"), "w") as f:
            f.write(FAKE_AWS)
        with open(os.path.join(bin_dir, "zip"), "w") as f:
            f.write("#!/bin/sh\n# zip -q -j out.zip in: make the file the script measures\ncp \"$4\" \"$3\"\n")
        with open(os.path.join(bin_dir, "sleep"), "w") as f:
            f.write("#!/bin/sh\n")
        for name in ("aws", "zip", "sleep"):
            os.chmod(os.path.join(bin_dir, name), 0o755)
        self.bin = bin_dir
        self.world = empty_account()

    def run_script(self, *args):
        world_path = os.path.join(self.dir, "world.json")
        calls_path = os.path.join(self.dir, "calls.jsonl")
        with open(world_path, "w") as f:
            json.dump(self.world, f)
        open(calls_path, "w").close()
        env = dict(os.environ, PATH=self.bin + os.pathsep + os.environ["PATH"], FAKE_WORLD=world_path, FAKE_CALLS=calls_path)
        p = subprocess.run(["bash", SCRIPT, *args], capture_output=True, text=True, env=env, timeout=600)
        with open(calls_path) as f:
            calls = [json.loads(line) for line in f if line.strip()]
        with open(world_path) as f:
            self.world = json.load(f)
        r = Result(p.returncode, p.stdout, p.stderr, calls, self.world)
        self.assertEqual([c["argv"] for c in calls if c["unknown"]], [], "the script made a call the fake does not know:\n" + r.text)
        return r

    def test_a_dry_run_on_a_new_account_reads_only(self):
        r = self.run_script()
        self.assertEqual(r.rc, 0, r.text)
        self.assertEqual(r.mutating(), [])
        self.assertIn("MODE: dry run", r.text)
        self.assertIn("[dry-run] would: create table indifferent-fun-marketing", r.text)
        self.assertIn("[dry-run] would: create function %s" % FUNCTION, r.text)
        self.assertIn("Sending mode: off (unchanged), 0 test recipient(s).", r.text)
        self.assertNotIn("function", self.world)

    def test_apply_builds_everything_with_sending_off(self):
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        w = self.world
        self.assertEqual(w["table"], {"index": True, "deletion_protection": True})
        self.assertEqual((w["ttl"], w["pitr"]), ("ENABLED", "ENABLED"))
        self.assertEqual(w["config_set"]["suppression"], "SuppressedReasons=BOUNCE,COMPLAINT")
        dims = w["destination"]["CloudWatchDestination"]["DimensionConfigurations"]
        self.assertEqual(dims[0]["DimensionName"], "campaign")
        self.assertEqual(dims[0]["DimensionValueSource"], "MESSAGE_TAG")
        self.assertTrue({"BOUNCE", "COMPLAINT", "SEND", "DELIVERY"} <= set(w["destination"]["MatchingEventTypes"]))
        env = w["function"]["env"]
        self.assertEqual(env["CAMPAIGNS_MODE"], "off")
        self.assertEqual(env["CAMPAIGN_TEST_RECIPIENTS"], "")
        self.assertEqual(env["SES_CONFIG_SET"], "indifferent-marketing")
        self.assertEqual(w["function"]["concurrency"], "1")
        self.assertEqual(w["rule"], {"schedule": "rate(5 minutes)", "state": "ENABLED"})
        self.assertEqual(w["permission"], "arn:aws:events:ap-south-1:%s:rule/indifferent-fun-campaigns-schedule" % ACCOUNT)
        self.assertEqual(set(w["alarms"]), {"indifferent-fun-marketing-bounce-rate", "indifferent-fun-marketing-complaint-rate",
                                            "indifferent-fun-campaigns-failed", "indifferent-fun-campaigns-errors"})
        for a in w["alarms"].values():
            self.assertEqual(a["actions"], "arn:aws:sns:ap-south-1:%s:indifferent-fun-email-alerts" % ACCOUNT)
        self.assertIn("OK: the worker runs in mode off", r.text)

    def test_the_role_can_send_only_through_the_marketing_set_and_cannot_schedule(self):
        self.assertEqual(self.run_script("--apply").rc, 0)
        statements = self.world["role"]["policy"]["Statement"]
        actions = {a for s in statements for a in ([s["Action"]] if isinstance(s["Action"], str) else s["Action"])}
        self.assertEqual(actions, {"ses:SendEmail", "ses:GetSuppressedDestination", "dynamodb:GetItem",
                                   "dynamodb:UpdateItem", "dynamodb:Query"})
        send = next(s for s in statements if s["Action"] == "ses:SendEmail")
        self.assertEqual(sorted(send["Resource"]), sorted([
            "arn:aws:ses:ap-south-1:%s:identity/indifferent.fun" % ACCOUNT,
            "arn:aws:ses:ap-south-1:%s:configuration-set/indifferent-marketing" % ACCOUNT]))
        users = next(s for s in statements if s.get("Sid") == "ReadProfiles")
        self.assertEqual(users["Action"], "dynamodb:GetItem")
        self.assertTrue(users["Resource"].endswith(":table/indifferent-fun-users"))

    def test_a_second_run_changes_nothing_it_does_not_need_to(self):
        self.assertEqual(self.run_script("--apply").rc, 0)
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        calls = r.mutating()
        for once in (["dynamodb", "create-table"], ["iam", "create-role"], ["lambda", "create-function"],
                     ["sesv2", "create-configuration-set"], ["lambda", "add-permission"],
                     ["dynamodb", "update-time-to-live"], ["dynamodb", "update-continuous-backups"]):
            self.assertNotIn(once, calls)

    def test_a_rerun_keeps_the_live_mode_and_recipients(self):
        self.assertEqual(self.run_script("--apply", "--mode", "allowlist", "--test-recipients", "me@example.com,qa@example.com").rc, 0)
        self.assertEqual(self.world["function"]["env"]["CAMPAIGNS_MODE"], "allowlist")
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        env = self.world["function"]["env"]
        self.assertEqual(env["CAMPAIGNS_MODE"], "allowlist")
        self.assertEqual(env["CAMPAIGN_TEST_RECIPIENTS"], "me@example.com,qa@example.com")
        self.assertIn("Sending mode: allowlist (unchanged), 2 test recipient(s).", r.text)
        self.assertNotIn("me@example.com", r.text, "addresses are not printed")

    def test_mode_off_stops_sending(self):
        self.assertEqual(self.run_script("--apply", "--mode", "allowlist", "--test-recipients", "me@example.com").rc, 0)
        r = self.run_script("--apply", "--mode", "off")
        self.assertEqual(r.rc, 0, r.text)
        self.assertEqual(self.world["function"]["env"]["CAMPAIGNS_MODE"], "off")
        self.assertIn("Sending mode: allowlist -> off", r.text)

    def test_live_needs_confirmation(self):
        r = self.run_script("--apply", "--mode", "live")
        self.assertEqual(r.rc, 1)
        self.assertIn("--confirm-live", r.text)
        self.assertEqual(r.calls, [])

    def test_live_is_refused_in_the_sandbox(self):
        self.world["ses_account"]["production"] = "False"
        r = self.run_script("--apply", "--mode", "live", "--confirm-live")
        self.assertEqual(r.rc, 1)
        self.assertIn("refusing --mode live while SES is in the sandbox", r.text)
        self.assertEqual(r.mutating(), [])

    def test_live_with_confirmation_switches_the_mode(self):
        self.assertEqual(self.run_script("--apply").rc, 0)
        r = self.run_script("--apply", "--mode", "live", "--confirm-live")
        self.assertEqual(r.rc, 0, r.text)
        self.assertEqual(self.world["function"]["env"]["CAMPAIGNS_MODE"], "live")
        self.assertIn("OK: the worker runs in mode live", r.text)

    def test_bad_arguments_are_refused_before_any_call(self):
        for args in (["--mode", "on"], ["--test-recipients", "not-an-address"], ["--test-recipients", "a@b.co, c@d.co"],
                     ["--frobnicate"], ["--mode"]):
            r = self.run_script("--apply", *args)
            self.assertEqual(r.rc, 1, args)
            self.assertEqual(r.calls, [], args)

    def test_prerequisites_are_checked(self):
        self.world["identity_verified"] = False
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 1)
        self.assertIn("is not a verified SES identity", r.text)
        self.assertEqual(r.mutating(), [])

        self.world = empty_account(topic=False)
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 1)
        self.assertIn("alerts topic", r.text)
        self.assertEqual(r.mutating(), [])

    def test_send_rate_must_stay_under_the_ses_limit(self):
        self.world["ses_account"]["rate"] = 1.0
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 1)
        self.assertIn("must stay under the SES MaxSendRate", r.text)
        self.assertEqual(r.mutating(), [])

    def test_a_table_without_the_index_is_not_touched(self):
        self.world["table"] = {"index": False}
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 1)
        self.assertIn("without the due-index", r.text)
        self.assertEqual(r.mutating(), [])


if __name__ == "__main__":
    unittest.main()
