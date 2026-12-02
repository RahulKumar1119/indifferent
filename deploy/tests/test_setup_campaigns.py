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
        ("lambda", "get-function-configuration"), ("lambda", "get-policy"), ("ssm", "get-parameter")}
WRITE = {("dynamodb", "create-table"), ("dynamodb", "wait"), ("dynamodb", "update-time-to-live"),
         ("dynamodb", "update-continuous-backups"), ("sesv2", "create-configuration-set"),
         ("sesv2", "create-configuration-set-event-destination"), ("sesv2", "update-configuration-set-event-destination"),
         ("cloudwatch", "put-metric-alarm"), ("iam", "create-role"), ("iam", "attach-role-policy"),
         ("iam", "put-role-policy"), ("lambda", "create-function"), ("lambda", "update-function-code"),
         ("lambda", "wait"), ("lambda", "update-function-configuration"), ("lambda", "put-function-concurrency"),
         ("logs", "create-log-group"), ("logs", "put-retention-policy"), ("events", "put-rule"),
         ("lambda", "add-permission"), ("events", "put-targets"), ("lambda", "invoke"), ("ssm", "put-parameter"),
         ("sns", "create-topic"), ("sns", "set-topic-attributes"), ("sns", "subscribe")}

FEEDBACK_FN = "indifferent-fun-marketing-feedback"
CAMPAIGNS_ROLE = "indifferent-fun-campaigns-role"

def fn_key():
    return "feedback_function" if flag("--function-name") == FEEDBACK_FN else "function"

def perm_key():
    return "feedback_permission" if flag("--function-name") == FEEDBACK_FN else "permission"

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
    if flag("--topic-arn").endswith(":indifferent-fun-marketing-feedback"):
        if "feedback_topic" not in w:
            notfound()
    elif not w.get("topic", True):
        notfound()
    print("{}")
elif (service, op) == ("sns", "create-topic"):
    w.setdefault("feedback_topic", {}); w.setdefault("topics_created", 0); w["topics_created"] += 1; save()
    print("arn:aws:sns:ap-south-1:%s:%s" % (w["account"], flag("--name")))
elif (service, op) == ("sns", "set-topic-attributes"):
    w.setdefault("feedback_topic", {})[flag("--attribute-name")] = json.loads(file_arg(flag("--attribute-value"))); save()
elif (service, op) == ("sns", "subscribe"):
    w.setdefault("subscriptions", {})[flag("--notification-endpoint")] = {"protocol": flag("--protocol"), "topic": flag("--topic-arn")}
    save(); print("arn:sub")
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
    import re
    name = re.search(r"Name=='([^']+)'", flag("--query")).group(1)
    print(name if name in w.get("destinations", {}) else "None")
elif op in ("create-configuration-set-event-destination", "update-configuration-set-event-destination"):
    name = flag("--event-destination-name")
    doc = json.loads(file_arg(flag("--event-destination")))
    w.setdefault("destinations", {})[name] = doc
    if name == "campaign-metrics":
        w["destination"] = doc
    save()
elif (service, op) == ("cloudwatch", "put-metric-alarm"):
    w.setdefault("alarms", {})[flag("--alarm-name")] = {"metric": flag("--metric-name"), "actions": flag("--alarm-actions")}
    save()
elif (service, op) == ("iam", "get-role"):
    exists = w.get("role") if flag("--role-name") == CAMPAIGNS_ROLE else w.get("roles", {}).get(flag("--role-name"))
    if not exists:
        sys.stderr.write("An error occurred (NoSuchEntity)\n"); sys.exit(254)
elif (service, op) == ("iam", "create-role"):
    role = {"trust": json.loads(file_arg(flag("--assume-role-policy-document")))}
    if flag("--role-name") == CAMPAIGNS_ROLE:
        w["role"] = role
    else:
        w.setdefault("roles", {})[flag("--role-name")] = role
    save()
    print("arn:aws:iam::%s:role/%s" % (w["account"], flag("--role-name")))
elif (service, op) == ("iam", "put-role-policy"):
    doc = json.loads(file_arg(flag("--policy-document")))
    if flag("--role-name") == "indifferent-fun-campaigns-role":
        w.setdefault("role", {})["policy"] = doc
    else:
        w.setdefault("other_policies", {})[flag("--role-name") + "/" + flag("--policy-name")] = doc
    save()
elif (service, op) == ("ssm", "get-parameter"):
    prm = w.get("ssm", {}).get(flag("--name"))
    if not prm:
        sys.stderr.write("An error occurred (ParameterNotFound)\n"); sys.exit(254)
    print(prm["Value"] if "--with-decryption" in argv else prm["Type"])
elif (service, op) == ("ssm", "put-parameter"):
    w.setdefault("ssm", {})[flag("--name")] = {"Type": flag("--type"), "Value": file_arg(flag("--value"))}; save()
    print("1")
elif (service, op) == ("lambda", "get-function"):
    if not w.get(fn_key()):
        notfound()
elif (service, op) == ("lambda", "get-function-configuration"):
    if flag("--function-name") == "indifferent-fun-api":
        api = w.get("api_function")
        if not api:
            notfound()
        print(json.dumps({"Environment": {"Variables": api["env"]}, "RevisionId": api["rev"], "LastUpdateStatus": "Successful"}))
    else:
        if not w.get("function"):
            notfound()
        q = flag("--query")
        print(w["function"]["env"].get(q.rsplit(".", 1)[1], "None"))
elif (service, op) == ("lambda", "create-function"):
    w[fn_key()] = {"env": json.loads(file_arg(flag("--environment")))["Variables"], "timeout": flag("--timeout"), "role": flag("--role")}
    save(); print("arn")
elif (service, op) == ("lambda", "update-function-configuration"):
    env = json.loads(file_arg(flag("--environment")))["Variables"]
    if flag("--function-name") == "indifferent-fun-api":
        if flag("--revision-id") != w["api_function"]["rev"]:
            sys.stderr.write("An error occurred (PreconditionFailedException)\n"); sys.exit(254)
        w["api_function"] = {"env": env, "rev": w["api_function"]["rev"] + "x"}
        w.setdefault("api_updates", 0)
        w["api_updates"] += 1
    else:
        w[fn_key()]["env"] = env
    save()
elif (service, op) == ("lambda", "put-function-concurrency"):
    w["function"]["concurrency"] = flag("--reserved-concurrent-executions"); save()
elif (service, op) == ("lambda", "get-policy"):
    if not w.get(perm_key()):
        notfound()
    print(json.dumps({"Statement": [{"Condition": {"ArnLike": {"AWS:SourceArn": w[perm_key()]}}}]}))
elif (service, op) == ("lambda", "add-permission"):
    w[perm_key()] = flag("--source-arn")
    if flag("--function-name") == FEEDBACK_FN:
        w["feedback_principal"] = flag("--principal")
    save()
elif (service, op) == ("events", "put-rule"):
    w["rule"] = {"schedule": flag("--schedule-expression"), "state": flag("--state")}; save()
elif (service, op) == ("events", "put-targets"):
    w["targets"] = flag("--targets"); save()
elif (service, op) == ("lambda", "invoke"):
    mode = w["function"]["env"]["CAMPAIGNS_MODE"]
    mode = mode if mode in ("allowlist", "live") else "off"
    open(argv[-1], "w").write(json.dumps({"mode": mode, "due": 0}, separators=(",", ":")))
'''


API_SECRETS = {"JWT_SECRET": "jwt-secret-value-123", "GOOGLE_CLIENT_SECRET": "oauth-secret-456", "USERS_TABLE": "indifferent-fun-users"}
KEY_PARAM = "/indifferent-fun/campaigns/UNSUBSCRIBE_SIGNING_KEY"
WEBHOOK_PARAM = "/indifferent-fun/campaigns/GITHUB_WEBHOOK_SECRET"


def empty_account(**over):
    w = {"account": ACCOUNT, "ses_account": {"production": "True", "max24": 50000.0, "rate": 14.0, "sent24": 3.0, "enabled": "True"},
         "api_function": {"env": dict(API_SECRETS), "rev": "rev-1"}}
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
        # The Privacy page promises no open or click tracking: SES adds a pixel and
        # rewrites links only when these events are recorded.
        self.assertFalse({"OPEN", "CLICK"} & set(w["destination"]["MatchingEventTypes"]))
        env = w["function"]["env"]
        self.assertEqual(env["CAMPAIGNS_MODE"], "off")
        self.assertEqual(env["CAMPAIGN_TEST_RECIPIENTS"], "")
        self.assertEqual(env["SES_CONFIG_SET"], "indifferent-marketing")
        self.assertEqual(w["function"]["concurrency"], "1")
        self.assertEqual(w["rule"], {"schedule": "rate(5 minutes)", "state": "ENABLED"})
        self.assertEqual(w["permission"], "arn:aws:events:ap-south-1:%s:rule/indifferent-fun-campaigns-schedule" % ACCOUNT)
        self.assertEqual(set(w["alarms"]), {"indifferent-fun-marketing-bounce-rate", "indifferent-fun-marketing-complaint-rate",
                                            "indifferent-fun-campaigns-failed", "indifferent-fun-campaigns-errors",
                                            "indifferent-fun-marketing-feedback-errors"})
        for a in w["alarms"].values():
            self.assertEqual(a["actions"], "arn:aws:sns:ap-south-1:%s:indifferent-fun-email-alerts" % ACCOUNT)
        self.assertIn("OK: the worker runs in mode off", r.text)

    def test_the_role_can_send_only_through_the_marketing_set_and_cannot_schedule(self):
        self.assertEqual(self.run_script("--apply").rc, 0)
        statements = self.world["role"]["policy"]["Statement"]
        actions = {a for s in statements for a in ([s["Action"]] if isinstance(s["Action"], str) else s["Action"])}
        self.assertEqual(actions, {"ses:SendEmail", "ses:GetSuppressedDestination", "dynamodb:GetItem",
                                   "dynamodb:UpdateItem", "dynamodb:Query", "dynamodb:PutItem", "dynamodb:Scan"})
        send = next(s for s in statements if s["Action"] == "ses:SendEmail")
        self.assertEqual(sorted(send["Resource"]), sorted([
            "arn:aws:ses:ap-south-1:%s:identity/indifferent.fun" % ACCOUNT,
            "arn:aws:ses:ap-south-1:%s:configuration-set/indifferent-marketing" % ACCOUNT]))
        users = next(s for s in statements if s.get("Sid") == "ReadProfilesAndFindTheAudience")
        self.assertEqual(sorted(users["Action"]), ["dynamodb:GetItem", "dynamodb:Scan"])
        self.assertTrue(users["Resource"].endswith(":table/indifferent-fun-users"))
        # Nothing may write to the users table.
        for st in statements:
            res = st["Resource"] if isinstance(st["Resource"], list) else [st["Resource"]]
            acts = st["Action"] if isinstance(st["Action"], list) else [st["Action"]]
            if any(r.endswith(":table/indifferent-fun-users") for r in res):
                self.assertFalse({"dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem"} & set(acts))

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

    def test_the_signing_key_is_made_once_and_shared_with_both_lambdas(self):
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        hook = self.world["ssm"][WEBHOOK_PARAM]["Value"]
        self.assertEqual(self.world["api_function"]["env"]["GITHUB_WEBHOOK_SECRET"], hook)
        self.assertEqual(self.world["api_function"]["env"]["GITHUB_REPOSITORY"], "RahulKumar1119/indifferent")
        self.assertNotIn("GITHUB_WEBHOOK_SECRET", self.world["function"]["env"], "the worker has no use for it")
        self.assertNotIn(hook, r.text, "the webhook secret was printed")
        for c in r.calls:
            self.assertFalse(any(hook in a for a in c["argv"]), "the webhook secret was an argument: %s" % c["call"])
        self.assertIn("Payload URL   https://api.indifferent.fun/webhooks/github", r.text)
        self.assertIn("Releases only", r.text)
        key = self.world["ssm"][KEY_PARAM]
        self.assertEqual(key["Type"], "SecureString")
        self.assertRegex(key["Value"], r"^[0-9a-f]{64}$")
        self.assertEqual(self.world["function"]["env"]["UNSUBSCRIBE_SIGNING_KEY"], key["Value"])
        api = self.world["api_function"]["env"]
        self.assertEqual(api["UNSUBSCRIBE_SIGNING_KEY"], key["Value"])
        self.assertEqual(api["MARKETING_TABLE"], "indifferent-fun-marketing")
        self.assertNotIn(key["Value"], r.text, "the key was printed")
        for c in r.calls:
            self.assertFalse(any(key["Value"] in a for a in c["argv"]), "the key was an argument: %s" % c["call"])

        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        self.assertNotIn(["ssm", "put-parameter"], r.mutating())
        self.assertEqual(self.world["ssm"][KEY_PARAM]["Value"], key["Value"])
        self.assertIn("already set on indifferent-fun-api", r.text)
        hook = self.world["ssm"][WEBHOOK_PARAM]
        self.assertEqual(hook["Type"], "SecureString")
        self.assertRegex(hook["Value"], r"^[0-9a-f]{64}$")
        self.assertEqual(self.world["api_updates"], 1)

    def test_the_api_environment_keeps_its_other_variables_and_secrets(self):
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        api = self.world["api_function"]["env"]
        for k, v in API_SECRETS.items():
            self.assertEqual(api[k], v)
            self.assertNotIn(v, r.text, "an API secret was printed")
        self.assertIn("keeping 3 other variable(s) as they were", r.text)

    def test_admins_are_set_when_given_and_kept_otherwise(self):
        r = self.run_script("--apply", "--admin-user-ids", "0f8fad5b-d9cb-469f-a165-70867728950e,112233445566778899")
        self.assertEqual(r.rc, 0, r.text)
        self.assertEqual(self.world["api_function"]["env"]["ADMIN_USER_IDS"], "0f8fad5b-d9cb-469f-a165-70867728950e,112233445566778899")
        self.assertIn("admins: 2 user id(s)", r.text)
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        self.assertEqual(self.world["api_function"]["env"]["ADMIN_USER_IDS"], "0f8fad5b-d9cb-469f-a165-70867728950e,112233445566778899")
        self.assertIn("admins: 2 user id(s) (kept)", r.text)

    def test_the_script_never_adds_the_webhook_to_github(self):
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        self.assertFalse(any(c["call"][0] not in ("sts", "sesv2", "sns", "dynamodb", "cloudwatch", "iam", "lambda", "logs", "events", "ssm")
                             for c in r.calls))

    def test_the_api_role_may_only_use_the_marketing_table(self):
        self.assertEqual(self.run_script("--apply").rc, 0)
        doc = self.world["other_policies"]["indifferent-fun-lambda-role/indifferent-fun-api-marketing"]
        (st,) = doc["Statement"]
        self.assertEqual(sorted(st["Action"]), ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:Query", "dynamodb:UpdateItem"])
        self.assertEqual(st["Resource"], "arn:aws:dynamodb:ap-south-1:%s:table/indifferent-fun-marketing" % ACCOUNT)

    def test_a_key_parameter_of_the_wrong_type_is_refused(self):
        self.world["ssm"] = {KEY_PARAM: {"Type": "String", "Value": "00" * 32}}
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 1)
        self.assertIn("not SecureString", r.text)

    def test_a_short_key_is_refused(self):
        self.world["ssm"] = {KEY_PARAM: {"Type": "SecureString", "Value": "abcd"}}
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 1)
        self.assertIn("not a hex key", r.text)

    def test_no_api_function_stops_the_script(self):
        del self.world["api_function"]
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 1)
        self.assertIn("could not read indifferent-fun-api", r.text)

    def test_complaints_reach_the_feedback_lambda_and_nothing_else(self):
        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        w = self.world
        topic = "arn:aws:sns:ap-south-1:%s:indifferent-fun-marketing-feedback" % ACCOUNT
        dest = w["destinations"]["complaints"]
        self.assertEqual(dest["MatchingEventTypes"], ["COMPLAINT"])
        self.assertEqual(dest["SnsDestination"]["TopicArn"], topic)
        (st,) = w["feedback_topic"]["Policy"]["Statement"]
        self.assertEqual(st["Principal"], {"Service": "ses.amazonaws.com"})
        self.assertEqual(st["Action"], "sns:Publish")
        self.assertEqual(st["Condition"]["ArnLike"]["AWS:SourceArn"],
                         "arn:aws:ses:ap-south-1:%s:configuration-set/indifferent-marketing" % ACCOUNT)
        self.assertEqual(st["Condition"]["StringEquals"]["AWS:SourceAccount"], ACCOUNT)
        fn = "arn:aws:lambda:ap-south-1:%s:function:indifferent-fun-marketing-feedback" % ACCOUNT
        self.assertEqual(w["subscriptions"][fn], {"protocol": "lambda", "topic": topic})
        self.assertEqual((w["feedback_permission"], w["feedback_principal"]), (topic, "sns.amazonaws.com"))
        env = w["feedback_function"]["env"]
        self.assertEqual(env, {"USERS_TABLE": "indifferent-fun-users", "MARKETING_TABLE": "indifferent-fun-marketing",
                               "FEEDBACK_TOPIC_ARN": topic})
        self.assertTrue(w["feedback_function"]["role"].endswith(":role/indifferent-fun-marketing-feedback-role"))
        doc = w["other_policies"]["indifferent-fun-marketing-feedback-role/indifferent-fun-marketing-feedback-permissions"]
        grants = {(st["Resource"].rsplit("/", 1)[1], a) for st in doc["Statement"] for a in st["Action"]}
        self.assertEqual(grants, {("indifferent-fun-users", "dynamodb:GetItem"), ("indifferent-fun-users", "dynamodb:UpdateItem"),
                                  ("indifferent-fun-marketing", "dynamodb:Query"), ("indifferent-fun-marketing", "dynamodb:UpdateItem")})
        # The metrics destination is still there, and still counts complaints.
        self.assertIn("COMPLAINT", w["destinations"]["campaign-metrics"]["MatchingEventTypes"])

        r = self.run_script("--apply")
        self.assertEqual(r.rc, 0, r.text)
        for once in (["sns", "create-topic"], ["iam", "create-role"], ["lambda", "create-function"], ["lambda", "add-permission"],
                     ["sesv2", "create-configuration-set-event-destination"]):
            self.assertNotIn(once, r.mutating(), once)

    def test_bad_arguments_are_refused_before_any_call(self):
        for args in (["--mode", "on"], ["--test-recipients", "not-an-address"], ["--test-recipients", "a@b.co, c@d.co"],
                     ["--frobnicate"], ["--mode"], ["--admin-user-ids", "a b"], ["--admin-user-ids", "x;rm"], ["--admin-user-ids"]):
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
