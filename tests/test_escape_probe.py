"""Regression coverage for the credential-free Manager build preflight."""
from contextlib import contextmanager, redirect_stderr, redirect_stdout
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from io import StringIO
import json
import os
from pathlib import Path
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'resources/csescape-runtime'))
from csescape import api, cli

MODEL = 'test-local-model'


def stream(stop, block=None, delta=None, model=MODEL):
    rows = [{'type': 'message_start', 'message': {
        'id': 'msg_cs_escape_synthetic', 'type': 'message', 'role': 'assistant',
        'model': model, 'content': [], 'stop_reason': None, 'stop_sequence': None,
        'usage': {'input_tokens': 1, 'output_tokens': 0},
    }}]
    if block is not None:
        rows += [{'type': 'content_block_start', 'index': 0, 'content_block': block},
                 {'type': 'content_block_delta', 'index': 0, 'delta': delta},
                 {'type': 'content_block_stop', 'index': 0}]
    rows += [{'type': 'message_delta', 'delta': {'stop_reason': stop, 'stop_sequence': None},
              'usage': {'output_tokens': 4}}, {'type': 'message_stop'}]
    return ''.join('event: ' + row['type'] + '\ndata: ' + json.dumps(row) + '\n\n' for row in rows).encode()


def tool_stream():
    return stream('tool_use', {'type': 'tool_use', 'id': 'test-id', 'name': 'cs_escape_probe', 'input': {}},
                  {'type': 'input_json_delta', 'partial_json': '{"value":"ping"}'})


def reply_stream(stop='end_turn', text='OK', model=MODEL):
    return stream(stop, {'type': 'text', 'text': ''}, {'type': 'text_delta', 'text': text}, model=model)


@contextmanager
def loopback(respond):
    requests = []
    guard = threading.Lock()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_GET(self):
            if self.path != '/v1/models?limit=100':
                self.send_error(404)
                return
            body = json.dumps({'data': [{'id': MODEL, 'display_name': MODEL}], 'has_more': False}).encode()
            self.send_response(200)
            self.send_header('Content-Type', 'application/json')
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self):
            if self.path not in ('/v1/messages', '/v1/messages/count_tokens'):
                self.send_error(404)
                return
            request = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
            if self.path.endswith('/count_tokens'):
                body = b'{"input_tokens":1}'
                kind = 'application/json'
            else:
                with guard:
                    requests.append(request)
                body = respond(request)
                kind = 'text/event-stream'
            self.send_response(200)
            self.send_header('Content-Type', kind)
            self.send_header('Content-Length', str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    with ThreadingHTTPServer(('127.0.0.1', 0), Handler) as server:
        thread = threading.Thread(target=server.serve_forever, args=(0.05,))
        thread.start()
        try:
            yield f'http://127.0.0.1:{server.server_port}', requests
        finally:
            server.shutdown()
            thread.join()


class EscapeProbeTests(unittest.TestCase):
    def test_thinking_budget_and_tool_round_trip(self):
        def respond(body):
            if body['max_tokens'] < 1024:
                return stream('max_tokens')
            return tool_stream() if 'tools' in body else reply_stream()

        with loopback(respond) as (base, requests):
            self.assertEqual(api.probe(base, MODEL)['tool_round_trip'], 'passed')
        self.assertEqual([r['max_tokens'] for r in requests], [1024, 1024])
        self.assertEqual([r['model'] for r in requests], [MODEL, MODEL])
        use = requests[1]['messages'][-2]['content'][0]
        result = requests[1]['messages'][-1]['content'][0]
        self.assertEqual((use['input'], result['tool_use_id'], result['content']), ({'value': 'ping'}, use['id'], 'ping'))

    def test_truncation_is_distinct_on_each_turn_even_with_partial_output(self):
        for first, code in [(True, 'tool_limit'), (False, 'reply_limit')]:
            with self.subTest(code=code):
                def respond(body):
                    if 'tools' in body:
                        return stream('max_tokens') if first else tool_stream()
                    return reply_stream('max_tokens')
                with loopback(respond) as (base, requests), self.assertRaises(api.ProbeError) as failure:
                    api.probe(base, MODEL)
                self.assertEqual(failure.exception.code, code)
                self.assertEqual(len(requests), 1 if first else 2)

    def test_completed_text_without_requested_tool_fails(self):
        with loopback(lambda _: reply_stream()) as (base, _), self.assertRaises(api.ProbeError) as failure:
            api.probe(base, MODEL)
        self.assertEqual(failure.exception.code, 'tool_choice_ignored')

    def test_tool_use_stop_without_tool_block_has_specific_error(self):
        with loopback(lambda _: stream('tool_use')) as (base, _), self.assertRaises(api.ProbeError) as failure:
            api.probe(base, MODEL)
        self.assertEqual(failure.exception.code, 'tool_block_missing')

    def test_fixture_supports_native_stream_and_count_tokens(self):
        from http.client import HTTPConnection
        events = reply_stream(text='CS_ESCAPE_SMOKE_OK').decode().strip().split('\n\n')
        names = []
        for event in events:
            name, payload = event.split('\n', 1)
            self.assertTrue(name.startswith('event: '))
            self.assertTrue(payload.startswith('data: '))
            body = json.loads(payload[6:])
            self.assertEqual(name[7:], body['type'])
            names.append(body['type'])
            if body['type'] == 'message_start':
                self.assertEqual(set(body['message']), {
                    'id', 'type', 'role', 'model', 'content', 'stop_reason', 'stop_sequence', 'usage'})
        self.assertEqual(names, ['message_start', 'content_block_start', 'content_block_delta',
                                 'content_block_stop', 'message_delta', 'message_stop'])
        with loopback(lambda _: reply_stream(text='CS_ESCAPE_SMOKE_OK')) as (base, requests):
            conn = HTTPConnection('127.0.0.1', int(base.rsplit(':', 1)[1]))
            try:
                conn.request('POST', '/v1/messages/count_tokens', json.dumps({'model': MODEL, 'messages': []}),
                             {'Content-Type': 'application/json'})
                response = conn.getresponse()
                self.assertEqual((response.status, json.loads(response.read())), (200, {'input_tokens': 1}))
            finally:
                conn.close()
            self.assertEqual(api.message(base, MODEL, [{'role': 'user', 'content': 'synthetic'}])[-1]['type'], 'message_stop')
        self.assertEqual(len(requests), 1)

    def check_cli_error(self, failing_step, exception, expected):
        with tempfile.TemporaryDirectory() as home:
            argv = ['cs_escape', 'build', '--api-base', 'http://127.0.0.1:1', '--model', MODEL,
                    '--source', home, '--manager-home', home, '--output', str(Path(home) / 'candidate.bundle')]
            stdout, stderr = StringIO(), StringIO()
            old_mask = os.umask(0o077)
            self.addCleanup(os.umask, old_mask)
            with patch.object(sys, 'argv', argv), patch.object(cli.bundle, 'check_platform'), \
                    patch.object(cli.bundle, 'official'), patch.object(cli.bundle, 'source_version', return_value='0.1.76'), \
                    patch.object(api, 'catalog', return_value=[MODEL]), \
                    patch.object(api, 'probe', return_value={}), patch.object(cli.bundle, 'build'), \
                    patch(failing_step, side_effect=exception), redirect_stdout(stdout), redirect_stderr(stderr):
                self.assertEqual(cli.main(manager=True), 1)
            self.assertEqual(json.loads(stdout.getvalue()), {'error': expected})
            self.assertEqual(stderr.getvalue(), '')
            self.assertFalse((Path(home) / 'candidate.bundle').exists())

    def test_cli_failure_envelope(self):
        for step, error, expected in [
            ('csescape.api.catalog', ConnectionRefusedError('private detail'), {'stage': 'catalog', 'code': 'connection'}),
            ('csescape.bundle.build', FileNotFoundError(2, 'private detail', 'node'), {'stage': 'build', 'code': 'node_missing'}),
            ('csescape.smoke.run', RuntimeError('private detail'), {'stage': 'smoke', 'code': 'failed'}),
        ]:
            with self.subTest(expected=expected):
                self.check_cli_error(step, error, expected)


if __name__ == '__main__':
    unittest.main()
