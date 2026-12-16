"""Use the instance owner's Unix socket to open a native session for one shutdown."""
import http.client
import http.cookies
import json
import os
from pathlib import Path
import socket
import stat
import sys
import urllib.parse


def shutdown(data, pid, port, generation):
    def check_lock():
        r = json.loads((data/'operon.lock').read_bytes())
        if (r['pid'],r['port'],r['started_at'],r['sock']) != (pid,port,generation,str(data/'daemon.sock')):
            raise ValueError('Instance generation changed')
    check_lock()
    st = (data/'daemon.sock').lstat()
    if not stat.S_ISSOCK(st.st_mode) or st.st_uid != os.getuid() or data.stat().st_mode & 0o022: raise ValueError('Unexpected control socket')
    class Control(http.client.HTTPConnection):
        def connect(self):
            self.sock = socket.socket(socket.AF_UNIX); self.sock.settimeout(3); self.sock.connect('daemon.sock')
    os.chdir(data); control = Control('localhost'); control.request('POST','/nonce',b''); response = control.getresponse()
    if response.status != 200: raise ValueError('Session unavailable')
    nonce = json.load(response); control.close(); host = nonce.get('url_host','localhost')
    if nonce['port'] != port or host not in ('localhost','127.0.0.1','::1','[::1]'): raise ValueError('Session origin mismatch')
    authority = f'{"[::1]" if host=="::1" else host}:{port}'; origin = 'http://'+authority
    jar = http.cookies.SimpleCookie()
    def request(method,path,body=None,extra=None):
        conn = http.client.HTTPConnection('127.0.0.1',port,timeout=3)
        headers = {'Host':authority,'Origin':origin,'Cookie':'; '.join(c.OutputString(attrs=[]) for c in jar.values()),**(extra or {})}
        try:
            conn.request(method,path,body,headers); res = conn.getresponse(); res.read()
            for key,value in res.getheaders():
                if key.lower()=='set-cookie': jar.load(value)
            return res.status
        finally: conn.close()
    if request('POST','/api/auth/nonce',urllib.parse.urlencode({'nonce':nonce['nonce'],'dest':'/'}),{'Content-Type':'application/x-www-form-urlencoded','Accept':'text/html'}) not in (200,302,303): raise ValueError('Session exchange failed')
    if request('GET','/') != 200: raise ValueError('Session initialization failed')
    check_lock()
    return request('POST','/daemon/shutdown',b'',{'x-operon-csrf':jar['operon_csrf'].value,'x-release-generation':generation})


if __name__=='__main__':
    try: print(shutdown(Path(sys.argv[1]),int(sys.argv[2]),int(sys.argv[3]),sys.argv[4]))
    except Exception: sys.exit('Native shutdown session failed')
