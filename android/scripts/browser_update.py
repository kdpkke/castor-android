#!/usr/bin/env python3
"""Propose newer versions of the bundled browser: GeckoView, uBlock Origin or AdGuard, one component at a time."""

import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import re
import struct
import subprocess
import sys
import urllib.error
import urllib.request
import zipfile
import zlib

import upstream


BRANCH = "browser-update/"
ENGINE = Path("android/app/src/main/java/com/muratoreware/castorandroid/BrowserEngine.kt")
VERSIONS = Path("android/gradle/libs.versions.toml")
NOTICE = Path("android/app/src/main/assets/extensions/NOTICE.txt")
GUIDE = Path("android/docs/ADBLOCK.md")
PACKAGES = Path("android/app/src/main/assets/extensions")
ADDONS = "https://addons.mozilla.org/"
MAVEN = "https://maven.mozilla.org/maven2/org/mozilla/geckoview/"
FIREFOX = "https://github.com/mozilla-firefox/firefox/"
NUMBER = r"\d+(?:\.\d+)+"
SHA256 = r"[0-9a-f]{64}"
# Packages are read whole; no component comes near this.
LARGEST = 400 * 1024 * 1024


class Blocker:
    def __init__(self, name, identity, slug, file, repository, label):
        self.name, self.identity, self.slug = name, identity, slug
        self.file, self.repository, self.label = file, repository, label


BLOCKERS = {
    "ublock-origin": Blocker("uBlock Origin", "uBlock0@raymondhill.net", "ublock-origin",
                             "ublock-origin.xpi", "gorhill/uBlock", "uBlock"),
    "adguard": Blocker("AdGuard AdBlocker", "adguardadblocker@adguard.com", "adguard-adblocker",
                       "adguard.xpi", "AdguardTeam/AdguardBrowserExtension", "AdGuard"),
}
COMPONENTS = ("geckoview", *BLOCKERS)


def number(text):
    if not re.fullmatch(NUMBER, text):
        raise ValueError(f"Unsupported version: {text!r}")
    return tuple(map(int, text.split(".")))


def fetch(url):
    # Only Mozilla serves what ends up in the app.
    if not url.startswith((ADDONS, MAVEN)):
        raise RuntimeError(f"Refusing to download from {url!r}")
    with urllib.request.urlopen(url, timeout=120) as response:
        data = response.read(LARGEST + 1)
    if len(data) > LARGEST:
        raise RuntimeError(f"{url} is larger than expected")
    return data


def verified(url, sha256):
    if not re.fullmatch(SHA256, sha256):
        raise RuntimeError(f"No usable checksum for {url}")
    data = fetch(url)
    if hashlib.sha256(data).hexdigest() != sha256:
        raise RuntimeError(f"{url} does not match its published checksum")
    return data


def rewrite(path, changes):
    """Replaces what each pattern's only match holds in its groups' place; anything else needs a person."""
    text = path.read_text(encoding="utf-8")
    for pattern, replacement in changes:
        text, count = re.subn(pattern, lambda match: match[1] + replacement + match[2], text, flags=re.MULTILINE)
        if count != 1:
            raise RuntimeError(f"{path} names {pattern!r} {count} times instead of once")
    path.write_text(text, encoding="utf-8", newline="\n")


def pinned(component):
    if component == "geckoview":
        return re.search(rf'^geckoview = "({NUMBER})"$', VERSIONS.read_text(encoding="utf-8"), re.MULTILINE)[1]
    blocker = BLOCKERS[component]
    return re.search(rf'"{re.escape(blocker.file)}",\s+"{SHA256}",\s+"({NUMBER})",',
                     ENGINE.read_text(encoding="utf-8"))[1]


def manifest(package):
    with zipfile.ZipFile(io.BytesIO(package)) as archive:
        return json.loads(archive.read("manifest.json").decode("utf-8-sig"))


def identity(declared):
    return declared.get("browser_specific_settings", declared.get("applications", {})).get("gecko", {}).get("id")


def grants(declared):
    """Everything the extension may do or reach, as its manifest asks for it."""
    asked = set(declared.get("permissions", [])) | set(declared.get("host_permissions", []))
    asked |= set(declared.get("optional_permissions", []))
    for script in declared.get("content_scripts", []):
        asked |= {f"content script on {match}" for match in script.get("matches", [])}
    return asked


def tagged(repository, tag):
    return upstream.run("gh", "api", f"repos/{repository}/git/ref/tags/{tag}", check=False).returncode == 0


def package_version(repository, tag):
    result = upstream.run("gh", "api", "-H", "Accept: application/vnd.github.raw+json",
                          f"repos/{repository}/contents/package.json?ref={tag}", check=False)
    return json.loads(result.stdout)["version"] if result.returncode == 0 else ""


def source_tag(blocker, version):
    """The tag whose source built this version: its license asks for that source beside the package."""
    if blocker.slug == "ublock-origin":
        return version if tagged(blocker.repository, version) else None
    # AdGuard adds the build to the version it publishes, 5.6.4+15 as 5.6.4.15, and tags it with or without it.
    release, build = version.rsplit(".", 1)
    for tag in (f"v{version}", f"v{release}"):
        if re.match(rf"{re.escape(release)}\+{build}(\.|$)", package_version(blocker.repository, tag)):
            return tag
    return None


def update_blocker(component):
    """Brings one blocker to its latest version; returns what to say of it, or None when there is nothing to do."""
    blocker = BLOCKERS[component]
    listed = json.loads(fetch(f"{ADDONS}api/v5/addons/addon/{blocker.slug}/"))["current_version"]
    version, file, current = listed["version"], listed["file"], pinned(component)
    if number(version) <= number(current):
        return None
    if file["status"] != "public" or not file["url"].startswith(f"{ADDONS}firefox/downloads/file/"):
        raise RuntimeError(f"{blocker.name} {version} is not a public Mozilla download")
    tag = source_tag(blocker, version)
    if tag is None:
        # The next run looks again: the source is often tagged after the package is out.
        print(f"{blocker.name} {version} waits for its source to be tagged")
        return None
    sha256 = file["hash"].removeprefix("sha256:")
    package = verified(file["url"], sha256)
    path = PACKAGES / blocker.file
    old, new = manifest(path.read_bytes()), manifest(package)
    if identity(new) != blocker.identity or new["version"] != version:
        raise RuntimeError(f"{file['url']} is not {blocker.name} {version}")
    gained = sorted(grants(new) - grants(old))
    review = [f"asks for more than before: {', '.join(f'`{grant}`' for grant in gained)}"] if gained else []
    if new["manifest_version"] != old["manifest_version"]:
        review.append(f"moves to manifest version {new['manifest_version']}")

    source = f"https://github.com/{blocker.repository}"
    escaped, name = re.escape(source), re.escape(blocker.name)
    path.write_bytes(package)
    rewrite(ENGINE, [
        (rf'("{re.escape(blocker.file)}",\s+"){SHA256}(",)', sha256),
        (rf'("{re.escape(blocker.file)}",\s+"{SHA256}",\s+"){NUMBER}(",)', version),
    ])
    rewrite(NOTICE, [
        (rf"^({name} ){NUMBER}()$", version),
        (rf"^({name} [^\n]+\n(?:[^\n]+\n)*?Signed package: )\S+()$", file["url"]),
        (rf"^({escaped}/tree/)\S+()$", tag),
        (rf"^(Source archive: {escaped}/archive/refs/tags/)\S+(\.tar\.gz)$", tag),
    ])
    rewrite(GUIDE, [
        (rf"^(\| {name} \| ){NUMBER}( \|)", version),
        (rf"^(\| {name} \|[^\n]*\[Signed AMO package\]\()[^)]+(\))", file["url"]),
        (rf"^(\| {name} \|[^\n]*\]\({escaped}/tree/)[^)]+(\))", tag),
        (rf"^(- {blocker.label} XPI SHA-256: `){SHA256}(`)$", sha256),
    ])
    return {"name": blocker.name, "old": current, "new": version, "review": review,
            "links": [file["url"], f"{source}/tree/{tag}"]}


def built_from(archive):
    """The Firefox commit GeckoView was built from, as its own about:buildconfig states it."""
    with zipfile.ZipFile(io.BytesIO(archive)) as package:
        omni = package.read("assets/omni.ja")
    # Mozilla puts the index of omni.ja first, where zipfile does not look for it: walk the files instead.
    at = -1
    while (at := omni.find(b"PK\x03\x04", at + 1)) >= 0:
        method, packed, size, name, extra = struct.unpack_from("<H8xIIHH", omni, at + 8)
        if not omni[at + 30:at + 30 + name].endswith(b"/buildconfig.html"):
            continue
        start = at + 30 + name + extra
        data = omni[start:start + (packed or size)]
        page = (zlib.decompress(data, -15) if method == 8 else data).decode("utf-8")
        commits = set(re.findall(rf"{re.escape(FIREFOX)}commit/([0-9a-f]{{40}})", page))
        if len(commits) == 1:
            return commits.pop()
    raise RuntimeError("GeckoView does not say which Firefox commit it was built from")


def update_geckoview():
    current = pinned("geckoview")
    versions = re.findall(rf"<version>({NUMBER})</version>",
                          fetch(f"{MAVEN}geckoview/maven-metadata.xml").decode("utf-8"))
    version = max(versions, key=number)
    if number(version) <= number(current):
        return None
    url = f"{MAVEN}geckoview-arm64-v8a/{version}/geckoview-arm64-v8a-{version}.aar"
    commit = built_from(verified(url, fetch(f"{url}.sha256").decode("ascii").strip()))
    page = f"{MAVEN}geckoview/{version}/"
    rewrite(VERSIONS, [(rf'^(geckoview = "){NUMBER}(")$', version)])
    rewrite(NOTICE, [
        (rf"^(Mozilla GeckoView ){NUMBER}()$", version),
        (rf"^({re.escape(MAVEN)}geckoview/){NUMBER}(/)$", version),
        (r"^(Exact native source revision [^\n]+\n)\S+()$", f"{FIREFOX}commit/{commit}"),
        (r"^(Source archive:\n)\S+()$", f"{FIREFOX}archive/{commit}.tar.gz"),
    ])
    rewrite(GUIDE, [
        (rf"^(\| GeckoView \| ){NUMBER}( \|)", version),
        (rf"^(\| GeckoView \|[^\n]*\({re.escape(MAVEN)}geckoview/){NUMBER}(/\))", version),
        (r"^(Gecko's exact native revision `)[0-9a-f]{40}(`)", commit),
    ])
    return {"name": "GeckoView", "old": current, "new": version, "review": [],
            "links": [page, f"{FIREFOX}commit/{commit}"]}


def update(component):
    return update_geckoview() if component == "geckoview" else update_blocker(component)


def owned(component):
    """The only files an update of this component may change on its own."""
    paths = {NOTICE, GUIDE}
    paths |= {VERSIONS} if component == "geckoview" else {ENGINE, PACKAGES / BLOCKERS[component].file}
    return {path.as_posix() for path in paths}


def prepare(repo, component):
    if upstream.git("status", "--porcelain"):
        raise RuntimeError("Start a browser update from a clean checkout")
    base = upstream.git("rev-parse", "HEAD")
    change = update(component)
    if change is None:
        upstream.output(ready=False, message=f"No newer {component}")
        return
    title = f"chore(android): update {change['name']} to {change['new']}"
    upstream.git("commit", "--all", "-m", title)
    head = upstream.git("rev-parse", "HEAD")
    if not set(upstream.git("diff", "--name-only", base, head).splitlines()) <= owned(component):
        raise RuntimeError("The update changed files it does not own")
    # Named after the commit it starts from: a version tried again on a newer main gets a branch of its own, and
    # nothing is ever pushed over.
    branch = f"{BRANCH}{component}-{change['new']}-{base[:12]}"
    owner = repo.split("/")[0]
    opened = []
    for pull in upstream.api(f"repos/{repo}/pulls?state=all&base=main&sort=created&direction=desc&per_page=100"):
        name = pull["head"]["ref"]
        if not name.startswith(f"{BRANCH}{component}-") or (pull["head"]["repo"] or {}).get("full_name") != repo:
            continue
        if pull["state"] == "open":
            opened.append(pull)
        elif not pull["merged_at"] and name.startswith(f"{BRANCH}{component}-{change['new']}-"):
            if not (pull["body"] or "").endswith(SUPERSEDED):
                upstream.output(ready=False,
                                message=f"#{pull['number']} was closed by hand; {change['new']} is left out")
                return
    if any(pull["head"]["ref"] == branch for pull in opened):
        upstream.output(ready=False, message=f"{change['name']} {change['new']} was already tried on this main")
        return
    upstream.git("push", "origin", f"HEAD:refs/heads/{branch}")
    automatic = not change["review"]
    body = (f"Updates {change['name']} from {change['old']} to {change['new']}, as published by Mozilla.\n\n"
            + "".join(f"- {link}\n" for link in change["links"])
            + "\nThe package's checksum, version and source links change with it. "
            + (f"[This run](https://github.com/{repo}/actions/runs/{run}) tests it. "
               if (run := os.environ.get("GITHUB_RUN_ID")) else "")
            + ("It " + "; it ".join(change["review"]) + ". **Needs a manual review and merge.**"
               if change["review"] else
               "Main advances only to this exact commit, once the whole Android validation passes."))
    pull = upstream.api(f"repos/{repo}/pulls", "POST",
                        {"title": title, "head": f"{owner}:{branch}", "base": "main", "body": body})
    for old in opened:
        # A newer attempt takes the place of the workflow's own earlier one, whose branch stays.
        upstream.api(f"repos/{repo}/pulls/{old['number']}", "PATCH",
                     {"state": "closed", "body": f"{old['body'] or ''}\n\nReplaced by #{pull['number']}.{SUPERSEDED}"})
    upstream.output(ready=True, head=head, base=base, pr=pull["number"], automatic=automatic)


# Tells a pull request the workflow replaced from one a person closed to leave that version out.
SUPERSEDED = "\n<!-- browser-update: replaced -->"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("operation", choices=("prepare", "complete", "files"))
    parser.add_argument("component", choices=COMPONENTS)
    parser.add_argument("--repo", default=os.environ.get("GITHUB_REPOSITORY"))
    parser.add_argument("--head")
    parser.add_argument("--base")
    parser.add_argument("--pr", type=int)
    args = parser.parse_args()
    if args.operation == "files":
        # Only edits the checkout, to review an update by hand.
        print(json.dumps(update(args.component), indent=2))
        return
    if not args.repo or not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", args.repo):
        parser.error("A GitHub owner/repository is required")
    if args.operation == "prepare":
        prepare(args.repo, args.component)
    else:
        if not all((args.head, args.base, args.pr)):
            parser.error("complete requires --head, --base and --pr")
        upstream.complete(args.repo, args.head, args.base, args.pr, prefix=f"{BRANCH}{args.component}-",
                          allowed=lambda paths: set(paths) <= owned(args.component))


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, ValueError, KeyError, TypeError, urllib.error.URLError, zipfile.BadZipFile,
            subprocess.CalledProcessError) as error:
        print(f"{type(error).__name__}: {error}", file=sys.stderr)
        if isinstance(error, subprocess.CalledProcessError):
            print(error.stderr, file=sys.stderr)
        sys.exit(1)
