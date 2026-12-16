"""Check the published Web assets in memory, using the pinned local 0.1.76 CLI as input."""
import argparse
import json
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / 'resources/csescape-runtime'))
from csescape import bundle, patches, patches_0176


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--node', default='node')
    parser.add_argument('--source', type=Path, default=bundle.INSTALLED)
    args = parser.parse_args()
    original = (args.source / bundle.CLI).read_bytes()
    if patches.sha(original) != patches_0176.SHA:
        parser.exit(1, 'Expected the pinned Claude Science 0.1.76 program.\n')

    published = bundle.relabel_assets(patches_0176.web_files(original))
    scripts = {name: data for name, data in published.items() if name.endswith(('.js', '.mjs'))}
    for name, data in scripts.items():
        checked = subprocess.run([args.node, '--input-type=module', '--check'], input=data,
                                 capture_output=True, timeout=30)
        if checked.returncode:
            parser.exit(1, f'JavaScript syntax check failed for {name} (exit {checked.returncode}).\n')
    print(f'Pinned Web scripts passed syntax checks: {len(scripts)}', flush=True)

    # Use the same renamed assets the Web server would serve. Pass bytes over a pipe
    # so testing needs neither a copy of the app nor a persistent workspace.
    sources = {}
    for stem in ('ControlPanelModal-eydnf6zm', 'ProjectSettings-kkg1tokm', 'index-hy9frvzd',
                 'CapabilitiesPage-ihqyxm3v'):
        name, = [name for name in scripts if name.startswith(f'assets/{stem}-cs-local-')]
        sources[stem] = scripts[name].decode('utf-8')
    result = subprocess.run([args.node, HERE / 'published_web.cjs'], input=json.dumps(sources).encode(),
                            timeout=30)
    return result.returncode


if __name__ == '__main__':
    sys.exit(main())
