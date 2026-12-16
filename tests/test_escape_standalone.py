"""Standalone 0.1.76 source admission, private home and build routing."""
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'resources/csescape-runtime'))
from csescape import bundle, cli, smoke


class StandaloneEscapeTests(unittest.TestCase):
    def test_failed_smoke_preserves_private_stage_evidence(self):
        with tempfile.TemporaryDirectory(prefix='cse-stage-', dir='/private/tmp') as temp:
            folder = Path(temp)
            with patch.object(smoke.tempfile, 'mkdtemp', return_value=temp):
                with smoke.preserved_smoke_dir() as selected:
                    self.assertEqual(selected, temp)
                    self.assertEqual(folder.stat().st_mode & 0o077, 0)
                    smoke.phase(folder, 'conversation')
                    with self.assertRaisesRegex(ValueError, 'synthetic failure'):
                        raise ValueError('synthetic failure')
            self.assertEqual((folder / 'smoke-stage.txt').read_text(), 'conversation\n')

    @unittest.skipUnless(os.environ.get('CS_TEST_PINNED_OFFICIAL') == '1',
                         'Opt in to testing the installed signed 0.1.76 source')
    def test_installed_source_is_exact_signed_0176(self):
        self.assertEqual(bundle.source_version(bundle.INSTALLED), '0.1.76')
        self.assertEqual(bundle.installed_kind(bundle.INSTALLED), 'pinned official 0.1.76')
        with patch.object(bundle, 'official', side_effect=ValueError('bad signature')):
            with self.assertRaisesRegex(ValueError, 'bad signature'):
                bundle.source_version(bundle.INSTALLED)

    @unittest.skipUnless(os.environ.get('CS_TEST_PINNED_OFFICIAL') == '1',
                         'Requires the pinned native 0.1.76 CLI')
    def test_native_storage_decision_precedes_optional_mirror_and_key_creation(self):
        from csescape import patches_0176
        original = (bundle.INSTALLED / bundle.CLI).read_bytes()
        built = patches_0176.cli_source(original)
        self.assertEqual(len(built), len(original))
        entry = built[patches_0176.JS_START:patches_0176.JS_END]
        self.assertEqual(entry.count(b'function dbo(e,t=csRelease.fileKeysOnly(e)?null:Yfl('), 1)
        self.assertEqual(entry.count(b'return g(y);csRelease.requireFreshKeys(e);if(t){'), 1)
        self.assertEqual(entry.count(b'e.post("/api/preferences/choose-folder",{preHandler:mN},csRelease.pickFolder)'), 1)
        self.assertIn(b'Directory is not under $HOME or a granted root.', entry)

    def test_home_requires_private_marked_root_and_short_native_socket(self):
        with tempfile.TemporaryDirectory(prefix='cse-home-', dir='/private/tmp') as temp:
            root = Path(temp).resolve(strict=True)
            root.chmod(0o700)
            marker = root / '.cs-escape-isolated-home'
            marker.write_text('CS Escape isolated home\n')
            marker.chmod(0o600)
            self.assertEqual(bundle.validate_isolated_home(root), root)
            marker.write_text('not this instance\n')
            with self.assertRaises(ValueError):
                bundle.validate_isolated_home(root)
            marker.write_text('CS Escape isolated home\n')
            root.chmod(0o755)
            with self.assertRaises(ValueError):
                bundle.validate_isolated_home(root)
            root.chmod(0o700)
            with self.assertRaises(FileNotFoundError):
                bundle.validate_isolated_home(root / '.claude-science' / 'missing')
            with patch.dict(os.environ, {'HOME': str(root)}), \
                    patch.object(bundle.pwd, 'getpwuid', return_value=type('Account', (), {'pw_dir': str(root)})()):
                with self.assertRaises(ValueError):
                    bundle.validate_isolated_home(root)
        with self.assertRaises((FileNotFoundError, ValueError)):
            bundle.validate_isolated_home(Path.home())

    def test_standalone_0176_build_has_private_home_and_strict_acceptance(self):
        with tempfile.TemporaryDirectory(prefix='cse-routing-', dir='/private/tmp') as temp:
            root = Path(temp).resolve(strict=True)
            root.chmod(0o700)
            isolated = root / 'private-home'
            isolated.mkdir(mode=0o700)
            (isolated / '.cs-escape-isolated-home').write_text('CS Escape isolated home\n')
            (isolated / '.cs-escape-isolated-home').chmod(0o600)
            source = root / 'source.app'
            source.mkdir()
            output = root / 'output.app'
            base = 'http://127.0.0.1:9876'
            args = cli.argspec().parse_args(['build', '--source', str(source), '--output', str(output),
                                             '--api-base', base, '--model', 'claude-custom-test',
                                             '--isolated-home', str(isolated)])
            calls = []

            def build(src, stage, address, model, *, manager_home, isolated_home):
                calls.append(('build', src, address, model, manager_home, isolated_home))
                return {'verified': True}

            def smoke(candidate, model, *, desktop):
                calls.append(('smoke', model, desktop))
                return {'native_chat': 'passed'}

            with patch.object(cli.bundle, 'source_version', return_value='0.1.76'), \
                    patch.object(cli.api, 'catalog', return_value=['claude-custom-test']), \
                    patch.object(cli.api, 'probe', return_value={'tool_round_trip': 'passed'}), \
                    patch.object(cli.bundle, 'build', side_effect=build), \
                    patch.object(cli.smoke, 'run', side_effect=smoke), \
                    patch.object(cli, 'publish_output', side_effect=lambda *args: calls.append(('publish',))), \
                    patch.object(cli.bundle, 'INSTALLED', Path('/Applications/Claude Science.app')):
                result, code = cli.dispatch(args, root)
            self.assertEqual(code, 0)
            self.assertEqual(result['validation']['native_chat'], 'passed')
            self.assertEqual(calls, [('build', source, base, 'claude-custom-test', None, isolated),
                                     ('smoke', 'claude-custom-test', True), ('publish',)])

            args.isolated_home = None
            calls.clear()
            with patch.object(cli.bundle, 'source_version', return_value='0.1.76'), \
                    patch.object(cli.bundle, 'build', side_effect=build), \
                    patch.object(cli.bundle, 'INSTALLED', Path('/Applications/Claude Science.app')):
                with self.assertRaisesRegex(cli.BuildStepError, 'isolated-home') as failure:
                    cli.dispatch(args, root)
            self.assertEqual(failure.exception.diagnostic['stage'], 'source')
            self.assertEqual(calls, [])

    def test_manager_preparation_uses_only_model_discovery(self):
        from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
        from threading import Thread

        requests = []

        class Provider(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                requests.append((self.command, self.path))
                self.send_response(200)
                self.end_headers()
                self.wfile.write(b'{"data":[{"id":"fixture"}]}')

            def do_POST(self):
                requests.append((self.command, self.path))
                self.send_error(405)

        with tempfile.TemporaryDirectory() as folder, ThreadingHTTPServer(('127.0.0.1', 0), Provider) as server:
            root = Path(folder)
            args = cli.argspec(manager=True).parse_args([
                'build', '--source', str(root / 'fixture.app'), '--output', str(root / 'fixture.bundle'),
                '--manager-home', str(root / 'home'), '--api-base', f'http://127.0.0.1:{server.server_port}',
                '--model', 'fixture'])
            thread = Thread(target=server.serve_forever)
            thread.start()
            try:
                # Exercise the real discovery and selection. Native build and lifecycle are separate checks.
                with patch.object(bundle, 'source_version', return_value='0.1.76'), \
                        patch.object(bundle, 'build', return_value={}), \
                        patch.object(smoke, 'run', return_value={'native_settings': 'passed'}) as lifecycle, \
                        patch.object(cli, 'publish_output'):
                    result, code = cli.dispatch(args, root)
                self.assertEqual(code, 0)
                self.assertFalse(lifecycle.call_args.kwargs['desktop'])
                self.assertEqual(requests, [('GET', '/v1/models?limit=100')])
                self.assertNotIn('native_chat', result['validation'])
            finally:
                server.shutdown()
                thread.join()

    def test_legacy_source_admission_remains_signature_pinned(self):
        from csescape import patches, patches_0176
        with patch.object(bundle, 'digest', return_value=patches.SHA), \
                patch.object(bundle, 'official', return_value={'verified': True}) as verified:
            self.assertEqual(bundle.source_version(Path('/private/tmp/legacy.app')), '0.1.75')
            verified.assert_called_once_with(Path('/private/tmp/legacy.app'))
        with patch.object(bundle, 'digest', return_value=patches_0176.SHA), \
                patch.object(bundle, 'official', return_value={'verified': True}) as verified:
            self.assertEqual(bundle.source_version(Path('/private/tmp/current.app')), '0.1.76')
            verified.assert_called_once_with(Path('/private/tmp/current.app'), manager=True)
        with patch.object(bundle, 'digest', return_value='unreviewed'):
            with self.assertRaises(ValueError):
                bundle.source_version(Path('/private/tmp/unreviewed.app'))


if __name__ == '__main__':
    unittest.main()
