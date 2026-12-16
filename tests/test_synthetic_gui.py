"""Synthetic-only two-model HTTP contract and routing audit regression."""
from http.client import HTTPConnection
import json
from pathlib import Path
import sys
import tempfile
import threading
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import synthetic_gui


class SyntheticGuiTests(unittest.TestCase):
    def test_two_models_route_and_only_model_ids_are_recorded(self):
        with tempfile.TemporaryDirectory(prefix='cse-model-fixture-') as folder, \
                patch.object(synthetic_gui, 'BASE', Path(folder)):
            with synthetic_gui.create_server(0) as server:
                thread = threading.Thread(target=server.serve_forever)
                thread.start()
                try:
                    def request(method, route, body=None):
                        conn = HTTPConnection('127.0.0.1', server.server_port, timeout=3)
                        try:
                            conn.request(method, route, json.dumps(body) if body is not None else None,
                                         {'Content-Type': 'application/json'})
                            response = conn.getresponse()
                            return response.status, response.read()
                        finally:
                            conn.close()

                    status, body = request('GET', '/v1/models?limit=100')
                    self.assertEqual(status, 200)
                    self.assertEqual([row['id'] for row in json.loads(body)['data']], list(synthetic_gui.MODELS))
                    for model, label in zip(synthetic_gui.MODELS, ('A', 'B')):
                        status, body = request('POST', '/v1/messages', {
                            'model': model, 'stream': True, 'messages': [{'role': 'user', 'content': 'synthetic'}]})
                        self.assertEqual(status, 200)
                        self.assertIn(f'CS_ESCAPE_GUI_SYNTHETIC_{label}'.encode(), body)
                        self.assertIn(json.dumps(model).encode(), body)
                    status, _ = request('POST', '/v1/messages', {'model': 'unlisted', 'messages': []})
                    self.assertEqual(status, 400)
                    rows = [json.loads(row) for row in (Path(folder) / 'synthetic-model-counts.jsonl').read_text().splitlines()]
                    self.assertEqual(rows, [{'model': model} for model in synthetic_gui.MODELS])
                finally:
                    server.shutdown()
                    thread.join(timeout=3)


if __name__ == '__main__':
    unittest.main()
