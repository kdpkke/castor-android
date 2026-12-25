import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import struct
import tempfile
import unittest
from unittest.mock import patch
import zipfile
import zlib

import browser_update
import upstream


CHECKOUT = Path(__file__).resolve().parents[2]
FETCH = browser_update.fetch
COMMIT = "0123456789abcdef0123456789abcdef01234567"
FILES = (browser_update.ENGINE, browser_update.VERSIONS, browser_update.NOTICE, browser_update.GUIDE)


def extension(identity, version, permissions=("tabs",), manifest_version=2, **more):
    data = io.BytesIO()
    with zipfile.ZipFile(data, "w") as package:
        package.writestr("manifest.json", "\ufeff" + json.dumps({
            "manifest_version": manifest_version, "version": version, "permissions": list(permissions),
            "browser_specific_settings": {"gecko": {"id": identity}}, **more}))
    return data.getvalue()


def engine(commit=COMMIT):
    page = f'<a href="https://github.com/mozilla-firefox/firefox/commit/{commit}">source</a>'.encode()
    packer = zlib.compressobj(wbits=-15)
    packed = packer.compress(page) + packer.flush()
    name = b"chrome/toolkit/content/global/buildconfig.html"
    # As Mozilla packs it: its index comes first, so Python's zipfile cannot open it.
    omni = b"\0" * 64 + struct.pack("<4s5H3I2H", b"PK\x03\x04", 20, 0, 8, 0, 0, 0, len(packed), len(page), len(name), 0)
    omni += name + packed
    data = io.BytesIO()
    with zipfile.ZipFile(data, "w") as package:
        package.writestr("assets/omni.ja", omni)
    return data.getvalue()


class Checkout(unittest.TestCase):
    """Runs on copies of the files the app is built from: an edit that breaks the next update fails here."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory(prefix="castor-browser-update-")
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.work = self.root / "work"
        for path in FILES:
            (self.work / path).parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(CHECKOUT / path, self.work / path)
        (self.work / browser_update.PACKAGES).mkdir(parents=True, exist_ok=True)
        for blocker in browser_update.BLOCKERS.values():
            (self.work / browser_update.PACKAGES / blocker.file).write_bytes(extension(blocker.identity, "1.0"))
        self.addCleanup(os.chdir, Path.cwd())
        os.chdir(self.work)
        self.served = {}
        self.tags = {"99.1.0": "", "v99.1.0": "99.1.0+4.build.20270101"}
        for target, replacement in (("fetch", self.fetch), ("tagged", lambda _, tag: tag in self.tags),
                                    ("package_version", lambda _, tag: self.tags.get(tag, ""))):
            patcher = patch.object(browser_update, target, side_effect=replacement)
            patcher.start()
            self.addCleanup(patcher.stop)

    def fetch(self, url):
        if url not in self.served:
            raise AssertionError(f"Unexpected download: {url}")
        return self.served[url]

    def publish(self, component, version, package=None, **changes):
        blocker = browser_update.BLOCKERS[component]
        package = extension(blocker.identity, version) if package is None else package
        url = f"https://addons.mozilla.org/firefox/downloads/file/9999999/{component}-{version}.xpi"
        file = {"status": "public", "url": url, "hash": f"sha256:{hashlib.sha256(package).hexdigest()}", **changes}
        self.served[url] = package
        self.served[f"https://addons.mozilla.org/api/v5/addons/addon/{blocker.slug}/"] = json.dumps(
            {"current_version": {"version": version, "file": file}}).encode()
        return package

    def publish_engine(self, version, sha256=None):
        base, package = browser_update.MAVEN, engine()
        self.served[f"{base}geckoview/maven-metadata.xml"] = (
            f"<latest>{version}</latest><version>{version}</version><version>99.0.20240101000000</version>").encode()
        url = f"{base}geckoview-arm64-v8a/{version}/geckoview-arm64-v8a-{version}.aar"
        self.served[url] = package
        self.served[f"{url}.sha256"] = (sha256 or hashlib.sha256(package).hexdigest()).encode()

    def texts(self):
        return {path: path.read_text(encoding="utf-8") for path in FILES}


class UpdateTest(Checkout):
    def test_a_blocker_is_updated_wherever_it_is_named(self):
        for component, version, tag in (("ublock-origin", "99.1.0", "99.1.0"), ("adguard", "99.1.0.4", "v99.1.0")):
            with self.subTest(component=component):
                blocker = browser_update.BLOCKERS[component]
                before, old = self.texts(), browser_update.pinned(component)
                package = self.publish(component, version)
                change = browser_update.update(component)
                self.assertEqual((change["old"], change["new"], change["review"]), (old, version, []))
                self.assertEqual((browser_update.PACKAGES / blocker.file).read_bytes(), package)
                self.assertEqual(browser_update.pinned(component), version)
                after = self.texts()
                self.assertEqual(after[browser_update.VERSIONS], before[browser_update.VERSIONS])
                self.assertIn(hashlib.sha256(package).hexdigest(), after[browser_update.ENGINE])
                self.assertIn(hashlib.sha256(package).hexdigest(), after[browser_update.GUIDE])
                for path in (browser_update.NOTICE, browser_update.GUIDE):
                    self.assertIn(f"https://github.com/{blocker.repository}/tree/{tag}", after[path])
                    self.assertNotIn(old, after[path])
                self.assertIn(f"/archive/refs/tags/{tag}.tar.gz", after[browser_update.NOTICE])
                self.assertIsNone(browser_update.update(component))

    def test_the_engine_is_updated_with_the_commit_it_was_built_from(self):
        old = browser_update.pinned("geckoview")
        self.publish_engine("999.0.20270101000000")
        change = browser_update.update("geckoview")
        self.assertEqual((change["old"], change["new"]), (old, "999.0.20270101000000"))
        after = self.texts()
        self.assertIn('geckoview = "999.0.20270101000000"', after[browser_update.VERSIONS])
        for path in (browser_update.NOTICE, browser_update.GUIDE):
            self.assertIn(COMMIT, after[path])
            self.assertNotIn(old, after[path])
        self.assertIn(f"firefox/archive/{COMMIT}.tar.gz", after[browser_update.NOTICE])

    def test_an_older_or_equal_version_changes_nothing(self):
        before = self.texts()
        self.publish("ublock-origin", "1.2.3")
        self.publish("adguard", browser_update.pinned("adguard"))
        self.publish_engine("100.0.20220425210429")
        for component in browser_update.COMPONENTS:
            self.assertIsNone(browser_update.update(component))
        self.assertEqual(self.texts(), before)

    def test_a_package_that_is_not_what_mozilla_lists_is_refused(self):
        blocker = browser_update.BLOCKERS["ublock-origin"]
        cases = {
            "checksum": dict(hash="sha256:" + "0" * 64),
            "no usable checksum": dict(hash="md5:1234"),
            "not a public": dict(status="disabled"),
            "not a public Mozilla": dict(url="https://example.invalid/ublock.xpi"),
            "is not uBlock Origin": dict(package=extension("other@example.invalid", "99.1.0")),
            "is not uBlock Origin 99.1.0": dict(package=extension(blocker.identity, "99.0.9")),
        }
        before = self.texts()
        for message, case in cases.items():
            with self.subTest(message=message):
                self.publish("ublock-origin", "99.1.0", **case)
                with self.assertRaisesRegex(RuntimeError, f"(?i){message}"):
                    browser_update.update("ublock-origin")
        self.publish_engine("999.0.20270101000000", sha256="0" * 64)
        with self.assertRaisesRegex(RuntimeError, "checksum"):
            browser_update.update("geckoview")
        self.assertEqual(self.texts(), before)

    def test_a_package_waits_until_its_source_is_tagged(self):
        self.publish("ublock-origin", "99.2.0")
        # The tag of the same release holds another build.
        self.publish("adguard", "99.1.0.5")
        for component in browser_update.BLOCKERS:
            self.assertIsNone(browser_update.update(component))

    def test_an_extension_that_asks_for_more_is_left_to_a_person(self):
        blocker = browser_update.BLOCKERS["ublock-origin"]
        for more in (dict(permissions=("tabs", "nativeMessaging")), dict(manifest_version=3),
                     dict(content_scripts=[{"matches": ["<all_urls>"]}]), dict(optional_permissions=["history"])):
            with self.subTest(more=more):
                self.setUp()
                self.publish("ublock-origin", "99.1.0", extension(blocker.identity, "99.1.0", **more))
                self.assertEqual(len(browser_update.update("ublock-origin")["review"]), 1)

    def test_nothing_is_downloaded_from_anywhere_else(self):
        for url in ("http://addons.mozilla.org/x", "https://addons.mozilla.org.example.invalid/x", "file:///etc/hosts"):
            with self.subTest(url=url), self.assertRaisesRegex(RuntimeError, "Refusing"):
                FETCH(url)

    def test_a_name_found_twice_is_not_guessed(self):
        self.publish("ublock-origin", "99.1.0")
        text = browser_update.NOTICE.read_text(encoding="utf-8")
        browser_update.NOTICE.write_text(text + "\nuBlock Origin 1.0\n", encoding="utf-8")
        with self.assertRaisesRegex(RuntimeError, "2 times instead of once"):
            browser_update.update("ublock-origin")


class ProposalTest(Checkout):
    def setUp(self):
        super().setUp()
        upstream.git("init", "-b", "main")
        upstream.git("config", "user.name", "Test Author")
        upstream.git("config", "user.email", "test@example.invalid")
        upstream.git("add", "--all")
        upstream.git("commit", "-m", "app")
        upstream.git("init", "--bare", str(self.root / "remote.git"))
        upstream.git("remote", "add", "origin", str(self.root / "remote.git"))
        upstream.git("push", "origin", "main")
        self.base = upstream.git("rev-parse", "HEAD")
        self.pulls, self.sent = [], []

    def api(self, path, method="GET", payload=None):
        if method == "GET":
            return self.pulls[0] if "/pulls/" in path else self.pulls
        self.sent.append((method, path, payload))
        return {"number": 9}

    def propose(self, component="ublock-origin"):
        with patch.object(upstream, "api", side_effect=self.api), patch.object(upstream, "output") as result:
            browser_update.prepare("owner/android", component)
        return result.call_args.kwargs

    def pull(self, number, version, state="open", merged_at=None, body="", base="0" * 12):
        return {"number": number, "state": state, "merged_at": merged_at, "body": body, "base": {"ref": "main"},
                "head": {"ref": f"browser-update/ublock-origin-{version}-{base}",
                         "repo": {"full_name": "owner/android"}}}

    def branches(self):
        return [line.split("refs/heads/")[1] for line in upstream.git("ls-remote", "--heads", "origin").splitlines()]

    def test_an_update_is_proposed_on_its_own_branch(self):
        self.publish("ublock-origin", "99.1.0")
        result = self.propose()
        head = upstream.git("rev-parse", "HEAD")
        self.assertEqual(result, dict(ready=True, head=head, base=self.base, pr=9, automatic=True))
        self.assertEqual(self.branches(), [f"browser-update/ublock-origin-99.1.0-{self.base[:12]}", "main"])
        self.assertTrue(upstream.git("ls-remote", "origin", "refs/heads/main").startswith(self.base))
        self.assertIn("exact commit", self.sent[0][2]["body"])

    def test_more_permissions_are_named_and_never_merged_alone(self):
        blocker = browser_update.BLOCKERS["ublock-origin"]
        self.publish("ublock-origin", "99.1.0", extension(blocker.identity, "99.1.0", ("tabs", "nativeMessaging")))
        self.assertFalse(self.propose()["automatic"])
        self.assertIn("`nativeMessaging`", self.sent[0][2]["body"])
        self.assertIn("manual review", self.sent[0][2]["body"])

    def test_a_new_attempt_replaces_the_earlier_one(self):
        self.publish("ublock-origin", "99.1.0")
        other = self.pull(4, "99.0.0")
        other["head"]["ref"] = "browser-update/adguard-99.0.0-000000000000"
        self.pulls = [self.pull(3, "99.0.0", body="Earlier"), other]
        self.assertTrue(self.propose()["ready"])
        self.assertEqual([(method, path) for method, path, _ in self.sent],
                         [("POST", "repos/owner/android/pulls"), ("PATCH", "repos/owner/android/pulls/3")])
        # One the workflow replaced is tried again; one a person closed is not.
        body = self.sent[1][2]["body"]
        for closed, ready in ((body, True), ("Earlier", False), (None, False)):
            with self.subTest(closed=closed):
                self.setUp()
                self.publish("ublock-origin", "99.1.0")
                self.pulls = [self.pull(3, "99.1.0", state="closed", body=closed)]
                self.assertEqual(self.propose()["ready"], ready)
                self.assertEqual(len(self.branches()), 2 if ready else 1)

    def test_a_version_already_tried_on_this_main_is_not_tried_again(self):
        self.publish("ublock-origin", "99.1.0")
        self.pulls = [self.pull(3, "99.1.0", base=self.base[:12])]
        self.assertFalse(self.propose()["ready"])
        self.assertEqual((self.branches(), self.sent), (["main"], []))

    def test_only_the_components_own_files_reach_main(self):
        self.publish("ublock-origin", "99.1.0")
        head = self.propose()["head"]
        branch = self.branches()[0]

        def publish(head, component="ublock-origin"):
            self.pulls = [{"number": 9, "state": "open", "base": {"ref": "main"},
                           "head": {"ref": branch, "sha": head, "repo": {"full_name": "owner/android"}}}]
            arguments = ["browser_update.py", "complete", component, "--repo", "owner/android",
                         "--head", head, "--base", self.base, "--pr", "9"]
            with patch.object(upstream, "api", side_effect=self.api), patch("sys.argv", arguments):
                browser_update.main()

        Path("extra.txt").write_text("not part of the update\n", encoding="utf-8")
        upstream.git("add", "extra.txt")
        upstream.git("commit", "-m", "late change")
        changed = upstream.git("rev-parse", "HEAD")
        upstream.git("push", "origin", f"HEAD:refs/heads/{branch}")
        with self.assertRaisesRegex(RuntimeError, "changed after validation"):
            publish(head)
        with self.assertRaisesRegex(RuntimeError, "manual review"):
            publish(changed)
        with self.assertRaisesRegex(RuntimeError, "no longer matches"):
            publish(changed, "adguard")
        self.assertTrue(upstream.git("ls-remote", "origin", "refs/heads/main").startswith(self.base))
        upstream.git("push", "--force", "origin", f"{head}:refs/heads/{branch}")
        publish(head)
        self.assertTrue(upstream.git("ls-remote", "origin", "refs/heads/main").startswith(head))


if __name__ == "__main__":
    unittest.main()
