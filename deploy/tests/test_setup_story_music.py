"""Tests for deploy/setup-story-music.sh against a stand-in for the aws command.
Nothing here touches AWS.
    python3 -m unittest deploy/tests/test_setup_story_music.py -v
"""
import json
import os
import shutil
import subprocess
import tempfile
import unittest

DEPLOY = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SCRIPT = os.path.join(DEPLOY, "setup-story-music.sh")
ACCOUNT = "123456789012"
SECRET = "DO-NOT-PRINT-9f3a7c21"

FAKE_AWS = r'''#!/usr/bin/env python3
import json, os, sys
W = json.load(open(os.environ["FAKE_WORLD"]))
CALLS = os.environ["FAKE_CALLS"]
a = sys.argv[1:]
service, op = a[0], a[1] if len(a) > 1 else ""
def flag(name):
    return a[a.index(name) + 1] if name in a else None
def save():
    json.dump(W, open(os.environ["FAKE_WORLD"], "w"))
with open(CALLS, "a") as f:
    f.write(json.dumps([service, op, a[2:]]) + "\n")
if (service, op) == ("sts", "get-caller-identity"):
    print(W.get("account", ""))
elif (service, op) == ("s3api", "get-bucket-lifecycle-configuration"):
    print(json.dumps(W.get("lifecycle", {"Rules": []})))
elif (service, op) == ("s3api", "put-bucket-lifecycle-configuration"):
    v = flag("--lifecycle-configuration")
    W["lifecycle"] = json.load(open(v[len("file://"):]))
    W["lifecycle_min_size"] = flag("--transition-default-minimum-object-size")
    save()
elif (service, op) == ("iam", "get-role"):
    if not W.get("role", True):
        sys.exit(254)
    print("{}")
elif (service, op) == ("iam", "put-role-policy"):
    W.setdefault("policies", {})[flag("--policy-name")] = json.load(open(flag("--policy-document")[len("file://"):]))
    save()
elif (service, op) == ("lambda", "get-function-configuration"):
    fn = W.get("lambda")
    if not fn:
        sys.stderr.write("not found\n")
        sys.exit(254)
    q = flag("--query")
    if q == "RevisionId":
        print(fn["revision"])
    elif q == "Environment.Variables":
        print(json.dumps(fn["env"]))
    else:
        print(json.dumps(fn))
elif (service, op) == ("lambda", "update-function-configuration"):
    env = json.load(open(flag("--environment")[len("file://"):]))["Variables"]
    W["lambda"]["env"] = env
    save()
elif (service, op) == ("lambda", "wait"):
    pass
else:
    sys.stderr.write("unexpected aws call: %s %s %s\n" % (service, op, a[2:]))
    sys.exit(97)
'''

def base_world():
    return {
        "account": ACCOUNT,
        "lifecycle": {"Rules": [
            {"ID": "temp-expiry", "Status": "Enabled", "Filter": {"Prefix": "temp/"}, "Expiration": {"Days": 1}},
            {"ID": "storyvideo-work-expiry", "Status": "Enabled", "Filter": {"Prefix": "storyvideo-work/"}, "Expiration": {"Days": 7}},
            {"ID": "story-preview-expiry", "Status": "Enabled", "Filter": {"Prefix": "story-preview/"}, "Expiration": {"Days": 2}},
        ]},
        "role": True,
        "lambda": {"revision": "rev-1", "env": {"S3_BUCKET": "indifferent-fun-assets", "JWT_SECRET": SECRET}},
    }


class SetupStoryMusicTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp()
        self.world = os.path.join(self.tmp, "world.json")
        self.calls_path = os.path.join(self.tmp, "calls.jsonl")
        self.bin = os.path.join(self.tmp, "bin")
        os.makedirs(self.bin)
        aws = os.path.join(self.bin, "aws")
        with open(aws, "w") as f:
            f.write(FAKE_AWS)
        os.chmod(aws, 0o755)
        self.write_world()

    def tearDown(self):
        shutil.rmtree(self.tmp, ignore_errors=True)

    def write_world(self, world=None):
        with open(self.world, "w") as f:
            json.dump(world or base_world(), f)
        open(self.calls_path, "w").close()

    def read_world(self):
        with open(self.world) as f:
            return json.load(f)

    def run_script(self, *args, world=None):
        if world is not None:
            self.write_world(world)
        env = dict(os.environ)
        env["PATH"] = self.bin + os.pathsep + env["PATH"]
        env["FAKE_WORLD"] = self.world
        env["FAKE_CALLS"] = self.calls_path
        return subprocess.run(["bash", SCRIPT, *args], env=env, text=True, capture_output=True)

    def calls(self):
        with open(self.calls_path) as f:
            return [json.loads(line) for line in f if line.strip()]

    def test_dry_run_changes_nothing(self):
        before = self.read_world()
        p = self.run_script()
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertEqual(self.read_world(), before)
        self.assertIn("expire after 7 days", p.stdout)
        self.assertIn("would run: aws iam put-role-policy", p.stdout)
        self.assertFalse(any(c[1] == "put-bucket-lifecycle-configuration" for c in self.calls()))
        self.assertFalse(any(c[1] == "update-function-configuration" for c in self.calls()))

    def test_apply_adds_the_seven_day_rules_and_the_iam_policy(self):
        p = self.run_script("--apply")
        self.assertEqual(p.returncode, 0, p.stderr)
        rules = {r["ID"]: r for r in self.read_world()["lifecycle"]["Rules"]}
        self.assertEqual(len(rules), 5)
        self.assertEqual(rules["story-music-upload-expiry"]["Filter"], {"Prefix": "storyvideo-music/"})
        self.assertEqual(rules["story-music-upload-expiry"]["Expiration"], {"Days": 7})
        self.assertEqual(rules["story-music-upload-expiry"]["NoncurrentVersionExpiration"], {"NoncurrentDays": 1})
        self.assertEqual(rules["story-music-upload-delete-markers"]["Expiration"], {"ExpiredObjectDeleteMarker": True})
        self.assertEqual(rules["storyvideo-work-expiry"]["Expiration"], {"Days": 7})
        self.assertTrue(os.path.exists("/tmp/story-music-lifecycle-before.json"))
        policy = self.read_world()["policies"]["indifferent-fun-api-story-music"]
        self.assertEqual(policy["Statement"][0]["Resource"], "arn:aws:s3:::indifferent-fun-assets/storyvideo-music/*")
        self.assertIn("s3:PutObject", policy["Statement"][0]["Action"])
        self.assertEqual(policy["Statement"][1]["Resource"], "arn:aws:s3:::indifferent-fun-assets/storyvideo/*")
        self.assertEqual(self.read_world()["lambda"]["env"], base_world()["lambda"]["env"])

    def test_second_apply_changes_nothing(self):
        self.assertEqual(self.run_script("--apply").returncode, 0)
        self.write_world(self.read_world())
        p = self.run_script("--apply")
        self.assertEqual(p.returncode, 0, p.stderr)
        self.assertIn("already there", p.stdout)
        self.assertFalse(any(c[1] == "put-bucket-lifecycle-configuration" for c in self.calls()))

    def test_enable_and_disable_only_change_the_music_settings(self):
        p = self.run_script("--apply", "--enable")
        self.assertEqual(p.returncode, 0, p.stderr)
        env = self.read_world()["lambda"]["env"]
        self.assertEqual(env["STORY_MUSIC_ENABLED"], "true")
        self.assertEqual(env["JWT_SECRET"], SECRET)
        self.assertNotIn(SECRET, p.stdout)
        self.assertEqual(self.run_script("--disable", "--apply").returncode, 0)
        env = self.read_world()["lambda"]["env"]
        self.assertEqual(env["STORY_MUSIC_ENABLED"], "false")
        self.assertNotIn("MUSIC_LIBRARY_PROVIDER", env)

    def test_library_settings_go_with_enable(self):
        p = self.run_script("--apply", "--enable", "--library-provider", "pixabay", "--library-manifest-key", "music/catalog.json")
        self.assertEqual(p.returncode, 0, p.stderr)
        env = self.read_world()["lambda"]["env"]
        self.assertEqual(env["MUSIC_LIBRARY_PROVIDER"], "pixabay")
        self.assertEqual(env["MUSIC_LIBRARY_MANIFEST_KEY"], "music/catalog.json")
        self.assertEqual(self.run_script("--apply", "--enable", "--library-provider", "pixabay").returncode, 1)

    def test_a_broad_rule_that_could_delete_uploads_is_refused(self):
        world = base_world()
        world["lifecycle"]["Rules"].append({"ID": "everything", "Status": "Enabled", "Filter": {"Prefix": ""}, "Expiration": {"Days": 1}})
        p = self.run_script("--apply", world=world)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("whole bucket", p.stdout + p.stderr)
        self.assertFalse(any(c[1] == "put-bucket-lifecycle-configuration" for c in self.calls()))

    def test_the_bucket_wide_old_version_cleanup_is_not_a_reason_to_refuse(self):
        # SEC-02's rule (deploy/setup-version-cleanup.sh) only removes expired
        # delete markers and versions that are no longer current.
        world = base_world()
        world["lifecycle"]["Rules"].append({"ID": "ExpireOldVersions", "Status": "Enabled", "Filter": {"Prefix": ""},
                                             "Expiration": {"ExpiredObjectDeleteMarker": True}, "NoncurrentVersionExpiration": {"NoncurrentDays": 180}})
        p = self.run_script("--apply", world=world)
        self.assertEqual(p.returncode, 0, p.stdout + p.stderr)
        rules = {r["ID"]: r for r in self.read_world()["lifecycle"]["Rules"]}
        self.assertIn("ExpireOldVersions", rules)
        self.assertEqual(rules["story-music-upload-expiry"]["Expiration"], {"Days": 7})
    def test_a_bucket_wide_rule_with_a_date_is_refused(self):
        world = base_world()
        world["lifecycle"]["Rules"].append({"ID": "dated", "Status": "Enabled", "Filter": {"Prefix": ""}, "Expiration": {"Date": "2027-01-01T00:00:00Z"}})
        p = self.run_script("--apply", world=world)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("whole bucket", p.stdout + p.stderr)
        self.assertFalse(any(c[1] == "put-bucket-lifecycle-configuration" for c in self.calls()))
    def test_a_rule_for_the_upload_prefix_with_a_shorter_life_is_refused(self):
        world = base_world()
        world["lifecycle"]["Rules"].append({"ID": "someone-elses", "Status": "Enabled", "Filter": {"Prefix": "storyvideo-music/"}, "Expiration": {"Days": 1}})
        p = self.run_script("--apply", world=world)
        self.assertNotEqual(p.returncode, 0)
        self.assertIn("also covers", p.stdout + p.stderr)


if __name__ == "__main__":
    unittest.main()
