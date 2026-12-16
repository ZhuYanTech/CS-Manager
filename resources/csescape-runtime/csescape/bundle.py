"""Verify and rebuild the exact signed upstream bundle."""
import hashlib
import json
import os
import pwd
from pathlib import Path
import platform
import plistlib
import subprocess

from . import patches, patches_0176

APP_NAME = "Claude Science.app"
WORKSPACE_NAME = "Claude Science Runtime.bundle"
WORKSPACE_ID = "com.cretu.csmanager.science-runtime"
INSTALLED = Path("/Applications") / APP_NAME
ID = "com.anthropic.claudescience"
TEAM = "Q6L2SF6YDW"
OFFICIAL_CODE = "4577e006d913fd7853a77fae688d4dcdd5f535b3"
COMPARISON_CODE = "3de1b25286af002f1a08755fea59968a5e357f6c"
COMPARISON_CLI = "f8f98c31e9a981fd8cae5cf4899094b08d5d6e1b183b2413a59fd8e33ba55d89"
RES = Path("Contents/Resources")
CLI = RES / "bin/claude-science"
ASAR = RES / "app.asar"
PLIST = Path("Contents/Info.plist")
INSTANCE = RES / "local-instance.json"
OFFICIAL_FILES = {
    CLI: patches.SHA,
    ASAR: "737b92a5b52d00c541d9e8e3620e3b90102896ce12a6cf5d4dc95fda0b04e99b",
    PLIST: "328542252ddd5223f5bd53871e55e2b31ba19da7ec7f3f3eabb3668fb13b60bd",
}
MANAGER_OFFICIAL_CODE = "14bcf43a0bcd02409837a8b84cf6bd74b3e48b21"
MANAGER_OFFICIAL_FILES = {
    CLI: patches_0176.SHA,
    ASAR: "247a181000f4d10f265c279b1625dc7b0197027684a5cd4691f556491374ae1f",
    PLIST: "e3441df151fb61ac16a79f621f09e95d75d8bfd9dc843dd8d451a3401c049a63",
}
SIGN = ("/usr/bin/codesign", "--force", "--sign", "-", "--timestamp=none",
        "--preserve-metadata=identifier,entitlements")
HERE = Path(__file__).resolve().parent


def run(*args, timeout=90, input=None):
    result = subprocess.run(args, timeout=timeout, capture_output=True, input=input)
    if result.returncode:
        raise RuntimeError(f"{Path(args[0]).name} failed ({result.returncode}): "
                           + result.stderr.decode(errors="replace").strip()[-1200:])
    return result


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def check_platform():
    if platform.system() != "Darwin" or platform.machine() != "arm64":
        raise RuntimeError("Use a native arm64 Python on macOS")


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as file:
        for chunk in iter(lambda: file.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def identity(app, version="0.1.75"):
    if app.is_symlink() or app.resolve(strict=True) != app or not app.is_dir():
        raise ValueError("Expected a real application bundle directory")
    run("/usr/bin/codesign", "--verify", "--deep", "--strict", app)
    detail = run("/usr/bin/codesign", "-dvvv", app).stderr.decode()
    signature = dict(line.split("=", 1) for line in detail.splitlines() if "=" in line)
    info = plistlib.loads((app / PLIST).read_bytes())
    if (info["CFBundleIdentifier"] != ID or info["CFBundleShortVersionString"] != version
            or info["CFBundleVersion"] != version or "(arm64)" not in signature.get("Format", "")):
        raise ValueError(f"Expected Claude Science {version} macOS arm64")
    return {"cdhash": signature["CDHash"], "team": signature.get("TeamIdentifier"),
            "cli": digest(app / CLI), "asar": digest(app / ASAR)}


def official(app, *, manager=False):
    version, code, files = (("0.1.76", MANAGER_OFFICIAL_CODE, MANAGER_OFFICIAL_FILES) if manager else
                            ("0.1.75", OFFICIAL_CODE, OFFICIAL_FILES))
    result = identity(app, version)
    if result["cdhash"] != code or result["team"] != TEAM:
        raise ValueError("Source is not the pinned official Anthropic build")
    requirement = f'identifier "{ID}" and anchor apple generic and certificate leaf[subject.OU] = "{TEAM}"'
    run("/usr/bin/codesign", "--verify", "--strict", "-R", "=" + requirement, app)
    for rel, expected in files.items():
        if digest(app / rel) != expected:
            raise ValueError(f"Source fingerprint mismatch for {rel}")
    return result


def source_version(app):
    """Only admit exact signed and fingerprint-pinned releases as build sources."""
    cli_hash = digest(app / CLI)
    if cli_hash == patches_0176.SHA:
        official(app, manager=True)
        return "0.1.76"
    if cli_hash == patches.SHA:
        official(app)
        return "0.1.75"
    raise ValueError("Source is not a reviewed official Claude Science release")


def validate_isolated_home(value):
    """Verify an existing private, dedicated home before binding a release to it."""
    home = Path(value).expanduser().absolute()
    st = home.lstat()
    marker = home / ".cs-escape-isolated-home"
    proof = marker.lstat()
    system_home = Path(pwd.getpwuid(os.getuid()).pw_dir).resolve(strict=True)
    if (not home.is_dir() or home.resolve(strict=True) != home or home in (system_home, system_home / '.claude-science')
            or len(os.fsencode(home / '.claude-science' / 'daemon.sock')) >= 104
            or st.st_uid != os.getuid() or st.st_mode & 0o077 or not marker.is_file()
            or proof.st_uid != os.getuid() or proof.st_nlink != 1 or proof.st_mode & 0o077
            or marker.read_bytes() != b'CS Escape isolated home\n'):
        raise ValueError("Expected a private, marked CS Escape home outside the account home")
    return home


def installed_kind(app):
    if digest(app / CLI) == patches_0176.SHA:
        source_version(app)
        return "pinned official 0.1.76"
    sig = identity(app)
    if sig["cdhash"] == OFFICIAL_CODE:
        official(app)
        return "pinned official"
    if (sig["cdhash"], sig["cli"], sig["asar"]) == (
            COMPARISON_CODE, COMPARISON_CLI, "c2260a2db69d34b8c16909f94e28a7a00aea9569629f036d9189df2fe2cda8fa"):
        return "previously validated comparison (read-only)"
    return "unknown signed 0.1.75 build"


def copy(app, target):
    if target.exists() or target.is_symlink():
        raise ValueError("Bundle destination already exists")
    run("/usr/bin/ditto", app, target)


def sign(app, version="0.1.75"):
    run(*SIGN, app)
    return identity(app, version)


def write_config(app, settings):
    (app / INSTANCE).write_text(json.dumps(settings, sort_keys=True) + "\n")


def relabel_assets(web):
    # Discard stale precompressed counterparts of assets whose content may change.
    mutable = (".js", ".mjs", ".html", ".css", ".json", ".webmanifest")
    web = {k: v for k, v in web.items()
           if not (k.endswith((".br", ".gz")) and k.rsplit(".", 1)[0].endswith(mutable)
                   and k.rsplit(".", 1)[0] in web)}
    tag = hashlib.sha256(b"".join(name.encode() + web[name] for name in sorted(web))).hexdigest()[:12]
    renamed = {name: name[:-3] + "-cs-local-" + tag + ".js" for name in web if name.endswith(".js")}
    basenames = {Path(old).name.encode(): Path(new).name.encode() for old, new in renamed.items()}
    if len(basenames) != len(renamed):
        raise ValueError("Ambiguous web asset basenames")
    rewritten = {}
    for name, content in web.items():
        if name.endswith(mutable):
            for old, new in basenames.items():
                content = content.replace(old, new)
        rewritten[renamed.get(name, name)] = content
    return rewritten


def cli_payload(original, current):
    profile = patches_0176 if current else patches
    binary = profile.cli_source(original)
    if len(binary) != len(original):
        raise ValueError("Patched executable size changed")
    web = profile.web_files(original)
    if not current:
        connector, = [name for name in web if name.startswith("assets/CapabilitiesPage-") and name.endswith(".js")]
        web[connector] = patches.patch_connectors(web[connector].decode(), "index-TYvijd1Q.js").encode()
    web = relabel_assets(web)
    run("node", "--input-type=module", "--check", input=binary[profile.JS_START:profile.JS_END])
    for name, data in web.items():
        if name.endswith(".js"):
            run("node", "--input-type=module", "--check", input=data)
    return binary, web


def write_runtime(app, binary, web):
    (app / CLI).write_bytes(binary)
    for name in ("release-bootstrap.cjs", "local-runtime.cjs", "release-session-stop.py"):
        data = (HERE / name).read_bytes()
        if name.endswith(".cjs"):
            run("node", "--check", input=data)
        (app / RES / name).write_bytes(data)
    root = app / RES / "local-web-dist"
    for name, data in web.items():
        target = root / name
        if not target.resolve().is_relative_to(root):
            raise ValueError("Web asset escaped its root")
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(data)


def verify_bun(original, binary, final):
    start, length = patches.bun_section(original)
    if patches.bun_section(final) != (start, length) or final[start:start + length] != binary[start:start + length]:
        raise ValueError("Signing changed the patched Bun section")


def workspace_identity(app):
    run("/usr/bin/codesign", "--verify", "--deep", "--strict", app)
    detail = run("/usr/bin/codesign", "-dvvv", app).stderr.decode()
    signature = dict(line.split("=", 1) for line in detail.splitlines() if "=" in line)
    if (signature.get("Identifier") != WORKSPACE_ID or signature.get("Format") != "bundle"
            or signature.get("Signature") != "adhoc"):
        raise ValueError("Invalid runtime bundle signature")
    return {"cdhash": signature["CDHash"], "cli": digest(app / CLI)}


def build_workspace(source, app, base, model, home):
    source_id = official(source, manager=True)
    original = (source / CLI).read_bytes()
    binary, web = cli_payload(original, True)
    app.mkdir(mode=0o700)
    (app / CLI).parent.mkdir(parents=True)
    (app / PLIST).write_bytes(plistlib.dumps({
        "CFBundleIdentifier": WORKSPACE_ID, "CFBundlePackageType": "BNDL",
        "CFBundleShortVersionString": "0.1.76", "CFBundleVersion": "0.1.76",
    }))
    write_runtime(app, binary, web)
    (app / CLI).chmod(0o700)
    run(*SIGN, "--options", "runtime", app / CLI)
    final = (app / CLI).read_bytes()
    verify_bun(original, binary, final)
    config = {"schema": 1, "baseURL": base, "model": model, "cliSHA256": patches.sha(final),
              "managerHome": str(Path(home).expanduser().resolve(strict=True))}
    write_config(app, config)
    run(*SIGN, app)
    result = workspace_identity(app)
    if result["cli"] != config["cliSHA256"] or official(source, manager=True) != source_id:
        raise ValueError("Source or patched executable changed during build")
    return result


def build(source, app, base, model, manager_home=None, isolated_home=None):
    if manager_home is not None:
        if isolated_home is not None:
            raise ValueError("Select one isolated workspace home")
        return build_workspace(source, app, base, model, manager_home)
    from . import standalone_desktop

    return standalone_desktop.build(source, app, base, model, isolated_home)

def isolated_copy(app, target, home, *, entries=(CLI,)):
    copy(app, target)
    settings = json.loads((app / INSTANCE).read_text())
    settings["smokeHome"] = str(home)
    write_config(target, settings)
    run(*SIGN, target)
    run("/usr/bin/codesign", "--verify", "--deep", "--strict", target)
    for entry in entries:
        if digest(app / entry) != digest(target / entry):
            raise ValueError("Smoke copy differs from candidate executable content")
