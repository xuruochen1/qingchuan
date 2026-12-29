"""Sample the Mac server's RSS during a local guest upload and a download.

Usage: python3 scripts/measure_memory.py /path/to/QingChuan
Uses an isolated directory and a loopback-only server. Needs ~512 MiB free.
"""
import hashlib
import http.client
import json
import pathlib
import socket
import statistics
import subprocess
import sys
import tempfile
import threading
import time
import urllib.parse

MIB = 1024 * 1024
SIZE = 512 * MIB


def main(binary, folder):
    with socket.socket() as sock:
        sock.bind(('127.0.0.1', 0))
        port = sock.getsockname()[1]
    process = subprocess.Popen(
        [binary, '-no-open', '-local', '-port', str(port), '-dir', str(folder)],
        stdout=subprocess.PIPE, text=True)
    phase = ['idle']
    samples = {key: [] for key in ('idle', 'upload', 'download', 'after')}
    stop = threading.Event()

    def sample():
        while not stop.is_set():
            name = phase[0]
            rss = subprocess.run(['ps', '-o', 'rss=', '-p', str(process.pid)],
                                 capture_output=True, text=True).stdout.strip()
            if rss.isdigit():
                samples[name].append(int(rss) / 1024)
            stop.wait(0.05)

    def request(path, cookie='', body=None):
        c = http.client.HTTPConnection('127.0.0.1', port, timeout=20)
        data = json.dumps(body).encode() if body is not None else None
        c.request('POST' if data else 'GET', '/api/' + path, data,
                  {'Cookie': cookie, 'X-Qingchuan': '1', 'Content-Type': 'application/json'})
        res = c.getresponse()
        raw = res.read()
        assert res.status in (200, 204), (path, res.status)
        session = res.getheader('Set-Cookie', '').split(';')[0]
        c.close()
        return json.loads(raw) if raw else None, session

    try:
        link = urllib.parse.urlsplit(process.stdout.readline().strip())
        secret = urllib.parse.parse_qs(link.fragment)['host'][0]
        _, owner = request('login', body={'host': secret})
        state, _ = request('state', owner)
        _, guest = request('login', body={'code': state['code'], 'name': 'Local test'})
        thread = threading.Thread(target=sample, daemon=True)
        thread.start()
        time.sleep(1)
        block = bytes(range(256)) * 4096
        upload = hashlib.sha256()
        phase[0] = 'upload'
        c = http.client.HTTPConnection('127.0.0.1', port, timeout=30)
        c.putrequest('POST', '/api/upload')
        for k, v in {'Cookie': guest, 'X-Qingchuan': '1', 'X-File-Name': 'test.bin',
                     'Content-Length': str(SIZE)}.items():
            c.putheader(k, v)
        c.endheaders()
        for _ in range(SIZE // MIB):
            c.send(block)
            upload.update(block)
            time.sleep(0.004)
        response = c.getresponse()
        assert response.status == 200
        item = json.loads(response.read())
        c.close()
        assert (folder / 'test.bin').stat().st_size == SIZE == item['size']
        phase[0] = 'download'
        c = http.client.HTTPConnection('127.0.0.1', port, timeout=30)
        c.request('GET', '/api/file/' + item['id'], headers={'Cookie': owner})
        response = c.getresponse()
        assert response.status == 200
        download = hashlib.sha256()
        while True:
            chunk = response.read(MIB)
            if not chunk:
                break
            download.update(chunk)
            time.sleep(0.004)
        c.close()
        assert download.digest() == upload.digest()
        phase[0] = 'after'
        time.sleep(1)
        stop.set()
        thread.join()
        request('stop', owner, {})
        assert process.wait(timeout=8) == 0
        assert (folder / 'test.bin').stat().st_size == SIZE
        print('512 MiB, SHA-256 matched, received file persisted after shutdown')
        for name, values in samples.items():
            print('%s: n=%d median=%.2f max=%.2f MiB RSS' %
                  (name, len(values), statistics.median(values), max(values)))
    finally:
        stop.set()
        if process.poll() is None:
            process.terminate()
            process.wait()


if __name__ == '__main__':
    with tempfile.TemporaryDirectory() as temp:
        main(sys.argv[1], pathlib.Path(temp))
