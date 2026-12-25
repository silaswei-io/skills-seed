#!/usr/bin/env python3
"""校验官方发行包后精简无效与重复文件，转换为高压缩统一 ZIP 供各平台 Go 二进制内嵌。"""
import hashlib
import io
import pathlib
import sys
import tarfile
import urllib.request
import zipfile

ROOT = pathlib.Path(__file__).resolve().parents[1]
VERSION = '1.6.7'
PLATFORMS = {'darwin': 'darwin', 'linux': 'linux', 'windows': 'win32'}
ARCHES = {'amd64': 'x64', 'arm64': 'arm64'}

SKIP_SUFFIXES = ('.map', '.d.ts', '.d.mts', '.d.cts', '.md', '.markdown')
SKIP_DOC_PREFIXES = ('README', 'CHANGELOG', 'HISTORY', 'AUTHORS', 'CONTRIBUTORS')
SKIP_PREFIXES = (
    'lib/node_modules/web-tree-sitter/lib/',
    'lib/node_modules/web-tree-sitter/src/',
)


def should_skip_entry(rel_posix: str, vendored_wasms: set[str], dist_js_text: str) -> bool:
    rel = pathlib.PurePosixPath(rel_posix)
    parts = rel.parts
    if not parts:
        return True
    name = parts[-1]
    if 'debug' in parts:
        return True
    if rel_posix.startswith(SKIP_PREFIXES):
        return True
    if name.endswith(SKIP_SUFFIXES):
        return True
    if name.upper().startswith(SKIP_DOC_PREFIXES):
        return True
    if rel_posix.startswith('lib/node_modules/tree-sitter-wasms/out/') and name.endswith('.wasm'):
        # 剔除与 vendored wasm 重复的同名语法包，以及官方 dist 代码完全未引用的冗余 wasm。
        if name in vendored_wasms or (dist_js_text and name not in dist_js_text):
            return True
    return False


def write_runtime_digest(digest: str) -> None:
    digest_file = ROOT / 'internal/codegraph/assets/runtime.zip.sha256'
    digest_file.write_text(digest + '\n', encoding='utf-8')


def main():
    system, arch = sys.argv[1:]
    platform = PLATFORMS[system]
    suffix = '.zip' if system == 'windows' else '.tar.gz'
    name = f'codegraph-{platform}-{ARCHES[arch]}{suffix}'
    base = f'https://github.com/colbymchenry/codegraph/releases/download/v{VERSION}/'
    checksums = urllib.request.urlopen(base + 'SHA256SUMS', timeout=60).read().decode()
    expected = next(line.split()[0] for line in checksums.splitlines() if line.split()[-1].lstrip('*') == name)
    data = urllib.request.urlopen(base + name, timeout=120).read()
    if hashlib.sha256(data).hexdigest() != expected:
        raise ValueError('CodeGraph checksum mismatch')
    entries = []
    if suffix == '.zip':
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            for entry in archive.infolist():
                if not entry.is_dir():
                    entries.append((entry.filename, archive.read(entry), entry.external_attr >> 16))
    else:
        with tarfile.open(fileobj=io.BytesIO(data), mode='r:gz') as archive:
            for entry in archive.getmembers():
                if entry.isfile():
                    entries.append((entry.name, archive.extractfile(entry).read(), entry.mode))

    # 官方包可能有顶层目录；以 Node 的同级目录作为运行组件根目录。
    executable = 'node.exe' if system == 'windows' else 'node'
    node_path = next(pathlib.PurePosixPath(name) for name, _, _ in entries if pathlib.PurePosixPath(name).name == executable)
    prefix = node_path.parent

    normalized = []
    vendored_wasms: set[str] = set()
    dist_js_chunks: list[str] = []
    for raw_name, content, mode in sorted(entries):
        relative = pathlib.PurePosixPath(raw_name).relative_to(prefix)
        if '..' in relative.parts or relative.is_absolute():
            raise ValueError('Unsafe archive path')
        rel_posix = relative.as_posix()
        normalized.append((rel_posix, content, mode))
        if rel_posix.startswith('lib/dist/extraction/wasm/') and rel_posix.endswith('.wasm'):
            vendored_wasms.add(relative.name)
        elif rel_posix.startswith('lib/dist/') and rel_posix.endswith('.js'):
            dist_js_chunks.append(content.decode('utf-8', errors='ignore'))

    dist_js_text = '\n'.join(dist_js_chunks)
    destination = ROOT / 'internal/codegraph/assets/runtime.zip'
    destination.parent.mkdir(parents=True, exist_ok=True)

    kept_count = 0
    skipped_count = 0
    with zipfile.ZipFile(destination, 'w', compression=zipfile.ZIP_DEFLATED, compresslevel=9) as output:
        for rel_posix, content, mode in normalized:
            if should_skip_entry(rel_posix, vendored_wasms, dist_js_text):
                skipped_count += 1
                continue
            info = zipfile.ZipInfo(rel_posix)
            info.external_attr = (mode & 0o777) << 16
            info.compress_type = zipfile.ZIP_DEFLATED
            output.writestr(info, content, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
            kept_count += 1

    runtime_digest = hashlib.sha256(destination.read_bytes()).hexdigest()
    write_runtime_digest(runtime_digest)
    print(
        f'Bundled CodeGraph {VERSION}: {destination} '
        f'(kept={kept_count}, skipped={skipped_count}, size={destination.stat().st_size}, sha256={runtime_digest[:16]})'
    )


if __name__ == '__main__':
    main()
