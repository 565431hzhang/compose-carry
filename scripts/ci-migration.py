import argparse
import base64
import json
import os
import pathlib
import platform
import subprocess
import tempfile
import time
import uuid

# Compose 5.8.1 retains service label_file paths and honors --no-env-resolution.
IMAGE = 'docker:29.10.2-dind'
ROOT = '/carry'
LIMIT = 16384


def command(args, data=None, expected=0, timeout=60):
    result = subprocess.run(args, input=data, capture_output=True, timeout=timeout)
    if result.returncode != expected:
        raise RuntimeError(f'{args[:5]}: exit {result.returncode}, wanted {expected}\n' + result.stdout.decode(errors='replace')[-4000:] + result.stderr.decode(errors='replace')[-4000:])
    return result.stdout


class Servers:
    def __init__(self, state, binary, arch):
        self.state, self.binary, self.arch = state, binary, arch
        self.names = []

    def execute(self, name, args, data=None, expected=0, user='1000:1000'):
        return command(['docker', 'exec', '-i', '--user', user, name] + args, data, expected)

    def shell(self, name, script, user='0:0'):
        return self.execute(name, ['sh', '-eu', '-c', script], user=user)

    def start(self, role):
        name = 'carry-ci-' + role + '-' + uuid.uuid4().hex
        self.names.append(name)
        self.state.write_text(json.dumps(self.names))
        command(['docker', 'run', '-d', '--privileged', '--name', name,
                 '--entrypoint', 'dockerd', IMAGE, '--host=unix:///var/run/docker.sock',
                 '--storage-driver=vfs', '--iptables=false', '--bridge=none'], timeout=90)
        deadline = time.monotonic() + 90
        while True:
            result = subprocess.run(['docker', 'exec', name, 'docker', 'info'], capture_output=True, timeout=15)
            if result.returncode == 0:
                break
            if time.monotonic() >= deadline:
                raise RuntimeError('DinD daemon did not become ready')
            time.sleep(1)
        command(['docker', 'cp', str(self.binary), name + ':/usr/local/bin/compose-carry'])
        self.shell(name, 'chmod 755 /usr/local/bin/compose-carry; mkdir /carry; chown 1000:1000 /carry; chmod 666 /var/run/docker.sock')
        self.shell(name, 'test "$(id -u)" = 1000; test "$(awk \'/CapEff/ {print $2}\' /proc/self/status)" = 0000000000000000', user='1000:1000')
        actual = self.execute(name, ['uname', '-m']).decode().strip()
        assert actual == {'amd64': 'x86_64', 'arm64': 'aarch64'}[self.arch], actual
        self.execute(name, ['compose-carry', '--version'])
        print('Compose:', self.execute(name, ['docker', 'compose', 'version', '--short']).decode().strip(), flush=True)
        print(f'Native {self.arch} {role}: non-root scanner, zero effective capabilities', flush=True)
        return name

    def put(self, name, filename, data):
        # Filenames are fixed test constants, never supplied by a snapshot.
        self.execute(name, ['sh', '-c', 'umask 077; cat > /carry/' + filename], data)

    def get(self, name, filename):
        return self.execute(name, ['cat', '/carry/' + filename])

    def pack_project(self, name, rendered, expected_bundle):
        # Compare the two public entry points on exactly the same project.
        args = ['compose-carry', 'pack', '-f', '/carry/compose-clean.json',
                '--expect-env-files', '2', '--expect-label-files', '1']
        self.execute(name, args + ['--out', '/carry/packed.json'])
        assert json.loads(self.get(name, 'packed.json')) == json.loads(expected_bundle)
        self.execute(name, args + ['--strict', '--out', '/carry/rejected.json'], expected=1)
        self.execute(name, ['compose-carry', 'export', '--config', '-', '--expect-env-files', '3',
                            '--out', '/carry/rejected.json'], rendered, expected=2)
        self.execute(name, ['test', '!', '-e', '/carry/rejected.json'])
        print('PASS: direct pack matches streamed export; strict and count errors write no bundle', flush=True)

        # Build inputs are opt-in. Use default file discovery, a real profile,
        # a shared build secret and a separate local build context.
        self.shell(name, 'mkdir /carry/project /carry/project/src /carry/project/base; '
                         'chown -R 1000:1000 /carry/project')
        self.put(name, 'project/src/Dockerfile', b'FROM scratch\n# private-build-body\n')
        self.put(name, 'project/token', b'private-build-secret\n')
        project = {'name': 'carry-build', 'services': {'worker': {
            'profiles': ['rebuild'],
            'develop': {'watch': [{'action': 'sync', 'path': './src', 'target': '/private-build-watch'}]},
            'build': {'context': './src', 'dockerfile': 'Dockerfile',
                'additional_contexts': {'base': './base'}, 'secrets': ['token'],
                'args': {'VALUE': 'private-build-argument'}}}}, 'secrets': {'token': {'file': './token'}}}
        self.put(name, 'project/compose.yaml', json.dumps(project).encode())
        self.execute(name, ['sh', '-ec', 'cd /carry/project && compose-carry pack --profile rebuild --include-build --include-watch --strict'])
        bundle = self.get(name, 'project/carry.json')
        assert b'private-build' not in bundle
        entries = json.loads(bundle)['paths']['entries']
        assert [e['dependency']['path'] for e in entries if e['dependency']['kind'] == 'watch'] == ['/carry/project/src']
        assert len(entries) == 5 and {(e['dependency']['path'], e['expected']) for e in entries} == {
            ('/carry/project/src', 'directory'), ('/carry/project/base', 'directory'),
            ('/carry/project/src/Dockerfile', 'file'), ('/carry/project/token', 'file')}
        self.shell(name, 'mv /carry/project /carry/rebuilt')
        moved = ['--bundle', '/carry/rebuilt/carry.json', '--move', '/carry/project=/carry/rebuilt', '--format', 'json']
        preview = json.loads(self.execute(name, ['compose-carry', 'inspect'] + moved))
        checked = json.loads(self.execute(name, ['compose-carry', 'check', '--all'] + moved))
        assert checked['paths']['summary']['matched'] == 5
        assert {p['target_path'] for p in preview['paths']} == {p['target_path'] for p in checked['paths']['results']}
        self.shell(name, 'rm /carry/rebuilt/src/Dockerfile')
        gap = json.loads(self.execute(name, ['compose-carry', 'check'] + moved, expected=1))
        assert gap['paths']['summary']['target_missing'] == 1
        problem, = gap['paths']['results']
        assert problem['dependency']['kind'] == 'dockerfile' and problem['hint']
        print('PASS: real Compose profile, build inputs, directory move and missing Dockerfile', flush=True)

    def source(self, name):
        self.shell(name, 'mkdir /carry/data /carry/shared /carry/locked; touch /carry/config /carry/locked/file; '
                         'chmod 700 /carry/locked; chown 1000:1000 /carry/data /carry/config')
        self.put(name, 'app.env', b'CARRY_FROM_FILE=private-ci-env-file\n')
        self.put(name, 'app.labels', b'com.example.carry=private-ci-label\n')
        config = {'name': 'carry-ci', 'services': {'app': {'image': 'busybox:latest',
            'environment': {'PASSWORD': 'private-ci-not-exported'},
            'env_file': ['./app.env', {'path': './local.env', 'required': False}],
            'devices': ['/dev/null:/dev/private-ci-device:r'],
            'label_file': ['./app.labels'], 'volumes': [
            {'type': 'bind', 'source': '/carry/data', 'target': '/data'},
            {'type': 'bind', 'source': '/carry/locked/file', 'target': '/locked'},
            {'type': 'volume', 'source': 'shared', 'target': '/shared'},
            {'type': 'volume', 'source': 'external', 'target': '/external'}],
            'configs': ['settings'], 'networks': ['edge']}},
            'configs': {'settings': {'file': '/carry/config'}},
            'volumes': {'external': {'external': True, 'name': 'carry-ci-volume'},
                        'shared': {'driver': 'local', 'driver_opts': {'type': 'none', 'o': 'bind,ro', 'device': '/carry/shared'}}},
            'networks': {'edge': {'external': True, 'name': 'carry-ci-network'}}}
        self.put(name, 'compose.json', json.dumps(config).encode())
        rendered = self.execute(name, ['docker', 'compose', '-f', '/carry/compose.json', 'config', '--no-env-resolution', '--format', 'json'])
        self.put(name, 'rendered.json', rendered)
        summary = self.execute(name, ['compose-carry', 'export', '--config', '/carry/rendered.json', '--out', '/carry/locked.json'])
        assert b'source_unverified=1' in summary
        assert b'env_file=2 (optional_absent=1) label_file=1' in summary
        full = json.loads(self.get(name, 'locked.json'))
        locked = [e for e in full['paths']['entries'] if e['dependency']['path'] == '/carry/locked/file']
        assert len(locked) == 1 and locked[0]['source']['state'] == 'permission_denied'
        config['services']['app']['volumes'].pop(1)
        self.put(name, 'compose-clean.json', json.dumps(config).encode())
        rendered = self.execute(name, ['docker', 'compose', '-f', '/carry/compose-clean.json', 'config', '--no-env-resolution', '--format', 'json'])
        self.execute(name, ['compose-carry', 'export', '--config', '-', '--out', '/carry/carry.json'], rendered)
        self.execute(name, ['test', '!', '-e', '/carry/clean.json'])
        bundle = self.get(name, 'carry.json')
        assert len(bundle) <= LIMIT and b'private-ci-not-exported' not in bundle and b'PASSWORD' not in bundle
        assert b'private-ci-env-file' not in bundle and b'private-ci-label' not in bundle
        paths = json.loads(bundle)['paths']['entries']
        assert {e['dependency']['kind'] for e in paths} == {'bind', 'named_bind', 'excluded', 'config', 'env_file', 'optional_env_file', 'label_file', 'device'}
        node, = [e for e in paths if e['dependency']['kind'] == 'device']
        assert node['dependency']['path'] == '/dev/null' and node['source']['device_number'] == '1:3'
        assert node['source']['type'] == 'char_device' and b'private-ci-device' not in bundle
        self.pack_project(name, rendered, bundle)
        print('PASS: streamed export bundle retains service file metadata without configuration secrets', flush=True)
        return bundle

    def target(self, name, bundle):
        self.put(name, 'carry.json', bundle)
        self.execute(name, ['test', '!', '-e', '/carry/clean.json'])
        self.shell(name, 'touch /carry/data; chown 1000:1000 /carry/data')
        base = ['compose-carry', 'check', '--bundle', '/carry/carry.json', '--format', 'json']
        no_context = json.loads(self.execute(name, base, expected=1))
        assert no_context['resources']['summary']['unverified'] == 2
        assert all(r['reason'] == 'context_required' for r in no_context['resources']['results'])
        args = base + ['--docker-context', 'default']
        gaps = json.loads(self.execute(name, args, expected=1))
        assert {r['status'] for r in gaps['paths']['results']} == {'target_missing', 'type_mismatch', 'excluded'}
        assert gaps['resources']['summary']['missing'] == 2
        shared = [r for r in gaps['paths']['results'] if r['dependency']['kind'] == 'named_bind']
        assert len(shared) == 1 and shared[0]['target_path'] == '/carry/shared' and shared[0]['status'] == 'target_missing'
        assert gaps['paths']['summary']['matched'] == 2  # Absent optional env_file and /dev/null.
        assert {r['dependency']['kind'] for r in gaps['paths']['results'] if r['status'] == 'target_missing'} == {
            'named_bind', 'config', 'env_file', 'label_file'}
        self.shell(name, 'rm /carry/data; mkdir /carry/data; touch /carry/config /carry/shared /carry/app.env /carry/app.labels; chown 1000:1000 /carry/data /carry/config /carry/app.env /carry/app.labels')
        self.execute(name, ['docker', 'volume', 'create', 'carry-ci-volume-renamed'])
        self.execute(name, ['docker', 'network', 'create', '--internal', 'carry-ci-network-renamed'])
        self.put(name, 'names.json', json.dumps({'volumes': {'carry-ci-volume': 'carry-ci-volume-renamed'}, 'networks': {'carry-ci-network': 'carry-ci-network-renamed'}}).encode())
        args += ['--resource-map', '/carry/names.json']
        wrong = json.loads(self.execute(name, args, expected=1))
        assert wrong['paths']['summary']['type_mismatch'] == 1 and wrong['resources']['summary']['present'] == 2
        assert any(r['dependency']['kind'] == 'named_bind' and r['expected'] == 'directory' and r['target']['type'] == 'file' for r in wrong['paths']['results'])
        self.shell(name, 'rm /carry/shared; mkdir /carry/shared')
        repaired = json.loads(self.execute(name, args))
        assert repaired['exit_code'] == 0 and repaired['paths']['summary']['matched'] == 7
        assert repaired['resources']['summary']['present'] == 2 and repaired['resources']['results'] == []
        assert len(repaired['paths']['results']) == 1 and repaired['paths']['results'][0]['status'] == 'excluded'
        wrong_node = json.loads(self.execute(name, args + ['--move', '/dev/null=/dev/zero'], expected=1))
        assert wrong_node['paths']['summary']['device_mismatch'] == 1
        device, = [r for r in wrong_node['paths']['results'] if r['status'] == 'device_mismatch']
        assert device['source']['device_number'] == '1:3' and device['target']['device_number'] == '1:5'
        assert device['hint'] and device['target_path'] == '/dev/zero'
        print('PASS: mapped character devices with different major:minor do not match', flush=True)
        self.execute(name, args + ['--fail-on-excluded'], expected=1)
        self.put(name, 'local.env', b'CARRY_LOCAL=private-ci-target\n')
        unexpected = json.loads(self.execute(name, args, expected=1))
        assert unexpected['exit_code'] == 1 and unexpected['paths']['summary']['target_unexpected'] == 1
        assert unexpected['paths']['summary']['matched'] == 6
        assert any(r['status'] == 'target_unexpected' and r['target_path'] == '/carry/local.env'
                   for r in unexpected['paths']['results'])
        self.shell(name, 'rm /carry/local.env')
        print('PASS: an extra optional env_file alone fails the destination check', flush=True)
        self.shell(name, 'mv /carry/data /carry/moved; mv /carry/shared /carry/relocated; mv /carry/app.env /carry/renamed.env')
        self.put(name, 'paths.json', b'{"/carry/data":"/carry/moved","/carry/shared":"/carry/relocated","/carry/app.env":"/carry/renamed.env"}')
        # Exercise a subtree move and an exact override on every target,
        # including the reverse-architecture jobs. Neither moves real files.
        self.put(name, 'tree.json', b'{"/carry/shared":"/carry/relocated","/carry/app.env":"/carry/renamed.env"}')
        tree = ['--move', '/carry/data=/carry/moved', '--path-map', '/carry/tree.json']
        assert json.loads(self.execute(name, args + tree))['paths']['summary']['matched'] == 7
        args += ['--path-map', '/carry/paths.json']
        preview = json.loads(self.execute(name, ['compose-carry', 'inspect', '--bundle', '/carry/carry.json', '--format', 'json',
                                                '--path-map', '/carry/paths.json', '--resource-map', '/carry/names.json']))
        assert preview['summary']['source_ok'] == 6 and preview['summary']['optional_absent'] == 1 and preview['summary']['excluded'] == 1
        assert all(p['status'] in ('source_ok', 'optional_absent', 'excluded') and 'target' not in p for p in preview['paths'])
        assert all(r['status'] == 'planned' for r in preview['resources'])
        mapped = json.loads(self.execute(name, args + ['--all']))
        assert {p['dependency']['id']: p['target_path'] for p in preview['paths']} == {p['dependency']['id']: p['target_path'] for p in mapped['paths']['results']}
        assert {(r['kind'], r['name']): r['checked_name'] for r in preview['resources']} == {
            (r['kind'], r['name']): r['checked_name'] for r in mapped['resources']['results']}
        assert any(r['dependency']['kind'] == 'env_file' and r['target_path'] == '/carry/renamed.env' and r['status'] == 'matched' for r in mapped['paths']['results'])
        assert any(r['target_path'] == '/carry/moved' for r in mapped['paths']['results'])
        assert any(r['dependency']['kind'] == 'named_bind' and r['target_path'] == '/carry/relocated' and r['status'] == 'matched' for r in mapped['paths']['results'])
        assert {r['checked_name'] for r in mapped['resources']['results']} == {'carry-ci-volume-renamed', 'carry-ci-network-renamed'}
        self.shell(name, 'rm /carry/config; ln -s /carry/moved /carry/config')
        linked = json.loads(self.execute(name, args, expected=1))
        assert linked['paths']['summary']['target_unverified'] == 1
        assert self.get(name, 'carry.json') == bundle
        self.execute(name, ['test', '!', '-e', '/carry/target.json'])
        print('PASS: streamed export, named bind directory and offline preview agree with mapped target checks', flush=True)
        print('PASS: unified check handles gaps, context, repairs, maps, strict exclusions and symlinks without target snapshots', flush=True)


def cleanup(state):
    if not state.exists():
        return
    names = json.loads(state.read_text())
    for name in names:
        assert name.startswith('carry-ci-') and all(c.isalnum() or c == '-' for c in name)
        existing = command(['docker', 'ps', '-aq', '--filter', 'name=^/' + name + '$']).strip()
        if existing:
            command(['docker', 'rm', '-fv', name], timeout=60)
        assert not command(['docker', 'ps', '-aq', '--filter', 'name=^/' + name + '$']).strip()
    state.unlink()
    print('CLEANED: owned DinD containers and anonymous volumes', flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('mode', choices=['source', 'target', 'cleanup'])
    parser.add_argument('--arch', choices=['amd64', 'arm64'])
    args = parser.parse_args()
    state = pathlib.Path(os.environ['CARRY_CI_STATE'])
    if args.mode == 'cleanup':
        cleanup(state)
        return
    assert platform.machine() == {'amd64': 'x86_64', 'arm64': 'aarch64'}[args.arch]
    assert command(['go', 'env', 'GOARCH']).decode().strip() == args.arch
    commit = command(['git', 'rev-parse', 'HEAD']).decode().strip()
    assert not state.exists(), 'Unclean previous test state'
    command(['docker', 'pull', IMAGE], timeout=180)
    with tempfile.TemporaryDirectory(prefix='carry-native-') as directory:
        binary = pathlib.Path(directory) / 'compose-carry'
        env = dict(os.environ, CGO_ENABLED='0')
        subprocess.run(['go', 'build', '-o', str(binary), './cmd/compose-carry'], env=env, check=True, timeout=120)
        servers = Servers(state, binary, args.arch)
        try:
            if args.mode == 'source':
                source, target = servers.start('source'), servers.start('target')
                bundle = servers.source(source)
                servers.target(target, bundle)
                payload = base64.b64encode(json.dumps({'arch': args.arch, 'commit': commit, 'bundle': json.loads(bundle)}, separators=(',', ':')).encode()).decode()
                assert len(payload) <= LIMIT
                with open(os.environ['GITHUB_OUTPUT'], 'a', encoding='utf-8') as output:
                    output.write('snapshot=' + payload + '\n')
            else:
                payload = os.environ['SOURCE_SNAPSHOT']
                assert 0 < len(payload) <= LIMIT
                decoded = base64.b64decode(payload, validate=True)
                assert len(decoded) <= LIMIT
                envelope = json.loads(decoded)
                assert envelope['arch'] == {'amd64': 'arm64', 'arm64': 'amd64'}[args.arch]
                assert envelope['commit'] == commit
                bundle = envelope['bundle']
                assert bundle['kind'] == 'compose-carry.bundle' and bundle['version'] == 1
                snapshot, resources = bundle['paths'], bundle['resources']
                assert snapshot['version'] == 1 and snapshot['phase'] == 'source'
                assert len(snapshot['entries']) == 8
                assert {e['dependency']['path'] for e in snapshot['entries']} == {'/carry/data', '/carry/shared', '/carry/config', '/carry/app.env', '/carry/local.env', '/carry/app.labels', '/dev/null', ''}
                assert resources['kind'] == 'compose-carry.resources' and resources['version'] == 1
                assert {(r['kind'], r['name']) for r in resources['resources']} == {('volume', 'carry-ci-volume'), ('network', 'carry-ci-network')}
                servers.target(servers.start('cross-target'), json.dumps(bundle).encode())
                print(f'PASS: actual {envelope["arch"]} export bundle checked on native {args.arch}', flush=True)
        finally:
            cleanup(state)


if __name__ == '__main__':
    main()
