import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import os from 'node:os';
import path from 'node:path';

const requirePackage = createRequire(import.meta.url);
const platform = 'linux/arm64';
const manifestFields = ['layoutVersion', 'sha', 'platform', 'files', 'images', 'contractVersions'];
const shaPattern = /^[0-9a-f]{40}$/;
const digestPattern = /^sha256:[0-9a-f]{64}$/;
const semver = /^[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.+-]+)?$/;
const npmName = /^(?:@[a-z0-9._-]+\/)?[a-z0-9._-]+$/i;
const goSum = /^h1:[A-Za-z0-9+/]{43}=$/;
const decoder = new TextDecoder('utf-8', { fatal: true });

class Rejected extends Error {}

function check(condition, code) {
  if (!condition) throw new Rejected(code);
}

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function sortedJSON(value, space = 0) {
  return JSON.stringify(value, (_, item) => item && typeof item === 'object' && !Array.isArray(item)
    ? Object.fromEntries(Object.keys(item).sort().map(key => [key, item[key]]))
    : item, space);
}

function equal(left, right) {
  return sortedJSON(left) === sortedJSON(right);
}

function json(bytes) {
  const text = decoder.decode(bytes);
  const result = JSON.parse(text);
  // JSON.parse alone accepts duplicate keys.
  check(!requirePackage('yaml').parseDocument(text, { schema: 'json', uniqueKeys: true }).errors.length,
    'duplicate-or-invalid-json');
  return result;
}

function yaml(bytes) {
  return requirePackage('yaml').parse(decoder.decode(bytes), { uniqueKeys: true });
}

function localCommand(program, args) {
  try {
    return execFileSync(program, args, {
      env: {
        PATH: process.env.PATH || '/usr/bin:/bin',
        HOME: os.homedir(),
        LANG: 'C', LC_ALL: 'C',
        GIT_CONFIG_GLOBAL: os.devNull, GIT_CONFIG_NOSYSTEM: '1', GIT_OPTIONAL_LOCKS: '0',
        GIT_NO_LAZY_FETCH: '1', GIT_ALLOW_PROTOCOL: '', GIT_TERMINAL_PROMPT: '0',
        GOENV: 'off', GOTOOLCHAIN: 'local', GOTELEMETRY: 'off', GOWORK: 'off',
        GOPROXY: 'off', GOSUMDB: 'off', GOVCS: '*:off',
      },
      stdio: ['ignore', 'pipe', 'pipe'],
      maxBuffer: 32 * 1024 * 1024,
    });
  } catch {
    throw new Rejected('local-source-or-tool-unavailable');
  }
}

function snapshot(sha) {
  check(shaPattern.test(sha), 'full-git-sha-required');
  const git = (...args) => localCommand('git', ['--no-replace-objects', ...args]);
  check(git('rev-parse', '--show-toplevel').toString().trim() === fs.realpathSync('.'),
    'repository-root-required');
  check(git('cat-file', '-t', sha).toString().trim() === 'commit', 'commit-required');
  const entries = new Map();
  const tree = git('ls-tree', '-r', '-z', sha, '--', 'contracts', 'deploy/v1/layout.json',
    'apps', 'packages', 'services', 'runtimes', 'package.json', 'pnpm-lock.yaml',
    'pnpm-workspace.yaml', 'go.work', 'go.work.sum', 'Makefile', 'scripts/release');
  for (const entry of decoder.decode(tree).split('\0').filter(Boolean)) {
    const tab = entry.indexOf('\t');
    const [mode, type, oid] = entry.slice(0, tab).split(' ');
    entries.set(entry.slice(tab + 1), { mode, type, oid });
  }
  return {
    names: [...entries.keys()].sort(),
    read(name) {
      const entry = entries.get(name);
      check(entry?.type === 'blob' && ['100644', '100755'].includes(entry.mode), 'missing-source-blob');
      return git('cat-file', 'blob', entry.oid);
    },
  };
}

function riskyName(name) {
  return /^(?:\.|private$|node_modules$|credentials(?:\.|$)|secrets(?:\.|$)|auth\.json$|keys\.enc$|id_(?:rsa|ed25519))/i.test(name)
    || /\.(?:pem|key|p12|pfx|dump|sqlite3?|db|map|tar|tgz|zip)$/i.test(name);
}

function safeRelative(name) {
  return typeof name === 'string' && /^[A-Za-z0-9_.@/-]+$/.test(name)
    && name.split('/').every(part => part && !riskyName(part));
}

// High-confidence patterns apply to the entire release, including embedded binary strings.
const sensitive = [
  ['private-key', /-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----(?:\r?\n|\\n)[A-Za-z0-9+/=]{16,}/],
  ['access-token', /\b(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{30,}|glpat-[A-Za-z0-9_-]{20,}|sk-[A-Za-z0-9_-]{24,}|xox[baprs]-[A-Za-z0-9-]{12,}|AKIA[A-Z0-9]{16}|AIza[A-Za-z0-9_-]{35}|eyJ[A-Za-z0-9_-]{20,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})\b/],
  ['credential-url', /\b(?:https?|postgres(?:ql)?|mysql|redis|mongodb(?:\+srv)?):\/\/[^\s/:@'"<>]+:[^\s/@'"<>]+@/i],
  ['private-path', /(?:\/Users\/[^/\s"'<>]+\/|\/home\/[^/\s"'<>]+\/|\/private\/tmp\/|\/(?:private\/)?var\/folders\/|\.feedback-desk\/v1\/[0-9a-f]{24})/],
];

function checkContent(bytes, evidence = false) {
  const text = evidence ? decoder.decode(bytes) : bytes.toString('latin1');
  for (const [code, pattern] of sensitive) {
    check(!pattern.test(text), `sensitive-${code}`);
  }
  if (evidence) {
    check(!text.includes('\0'), 'evidence-must-be-text');
    check(!/\b(?:https?|wss?|postgres(?:ql)?|mysql|redis):\/\/[^\s"'<>]+/i.test(text),
      'sensitive-evidence-url');
    check(!/-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----|\bBearer[ \t]+[A-Za-z0-9._+/=-]+/i.test(text),
      'sensitive-evidence-credential');
    const assignments = /(?:^|[\s{,])["']?[A-Za-z0-9_-]*(?:password|passwd|token|secret|api[_-]?key|private[_-]?key|access[_-]?key|recovery[_-]?code|pairing[_-]?code)["']?[ \t]*[:=][ \t]*(?:"([^"\r\n]*)"|'([^'\r\n]*)'|([A-Za-z0-9_.+/=-]+))/gim;
    for (const match of text.matchAll(assignments)) {
      const value = match[1] ?? match[2] ?? match[3];
      check(/^(?:null|true|false|\[redacted\]|<redacted>|\*+)?$/i.test(value), 'sensitive-evidence-assignment');
    }
  }
}

function readRegular(file, mode) {
  const entry = fs.lstatSync(file);
  check(entry.isFile() && entry.nlink === 1, 'regular-single-link-file-required');
  const fd = fs.openSync(file, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
  try {
    const before = fs.fstatSync(fd);
    check(before.isFile() && before.nlink === 1 && before.ino === entry.ino && before.dev === entry.dev,
      'regular-single-link-file-required');
    check(mode === undefined || (before.mode & 0o7777) === mode, 'artifact-mode-mismatch');
    const bytes = fs.readFileSync(fd);
    const after = fs.fstatSync(fd);
    check(bytes.length === before.size && before.size === after.size && before.mtimeMs === after.mtimeMs
      && before.ctimeMs === after.ctimeMs, 'file-changed-during-check');
    return bytes;
  } finally {
    fs.closeSync(fd);
  }
}

function releaseFiles(directory, prefix = '') {
  const files = [];
  check(fs.lstatSync(directory).isDirectory(), 'regular-release-directory-required');
  const children = fs.readdirSync(directory).sort();
  check(children.length > 0, 'empty-release-directory');
  for (const child of children) {
    const name = prefix + child;
    check(safeRelative(name), 'unsafe-release-path');
    const full = path.join(directory, child);
    const stat = fs.lstatSync(full);
    if (stat.isDirectory()) {
      files.push(...releaseFiles(full, name + '/'));
    } else {
      check(stat.isFile() && stat.nlink === 1, 'regular-single-link-file-required');
      files.push([name, {
        dev: stat.dev, ino: stat.ino, size: stat.size, mode: stat.mode,
        mtimeMs: stat.mtimeMs, ctimeMs: stat.ctimeMs,
      }]);
    }
  }
  return files;
}

function contractVersions(files) {
  const versions = {};
  for (const [name, bytes] of files) {
    let version;
    if (name.endsWith('/openapi.yaml') || name.endsWith('.openapi.yaml')) {
      version = yaml(bytes).info?.version;
      check(typeof version === 'string', 'contract-version-required');
    } else if (name.endsWith('.schema.json')) {
      version = json(bytes).properties?.schema_version?.const;
    } else if (name.endsWith('/operations.json')) {
      version = json(bytes).version;
      check(typeof version === 'string', 'contract-version-required');
    }
    if (version !== undefined) {
      check(typeof version === 'string' && /^[0-9]+(?:\.[0-9]+){1,2}$/.test(version),
        'invalid-contract-version');
      versions[name] = version;
    }
  }
  check(Object.keys(versions).length > 0, 'contract-version-required');
  return versions;
}

function dependencyInputs(source, toolchain) {
  const roots = ['package.json', 'pnpm-lock.yaml', 'pnpm-workspace.yaml', 'go.work', 'go.work.sum',
    'Makefile', 'scripts/release/build.sh', 'scripts/release/build.py', 'scripts/release/build.mk'];
  const workspace = source.names.filter(name =>
    /^(?:apps|packages)\/[^/]+\/package\.json$/.test(name)
    || /^(?:services|runtimes)\/[^/]+\/go\.(?:mod|sum)$/.test(name));
  const inputs = new Map([...roots, ...workspace].map(name => [name, source.read(name)]));
  const inputDigests = Object.fromEntries([...inputs].map(([name, bytes]) => [name, sha256(bytes)]));
  const root = json(inputs.get('package.json'));
  check(root.packageManager === `pnpm@${toolchain.pnpm}` && root.engines?.node === toolchain.node
    && decoder.decode(inputs.get('go.work')).split(/\r?\n/).includes(`toolchain go${toolchain.go}`),
  'toolchain-lock-mismatch');
  check(requirePackage('yaml/package.json').version === root.devDependencies.yaml, 'yaml-version-mismatch');

  const lock = yaml(inputs.get('pnpm-lock.yaml'));
  check(lock.lockfileVersion === '9.0' && lock.packages && Object.keys(lock.packages).length, 'pnpm-lock-mismatch');
  const packages = {};
  for (const [name, pkg] of Object.entries(lock.packages)) {
    const split = name.lastIndexOf('@');
    const integrity = pkg.resolution?.integrity;
    check(npmName.test(name.slice(0, split)) && semver.test(name.slice(split + 1))
      && typeof integrity === 'string' && /^sha512-[A-Za-z0-9+/]{86}==$/.test(integrity),
    'unsupported-pnpm-resolution');
    packages[name] = integrity;
  }
  const workspacePackages = {};
  const modules = new Map();
  const sums = new Set();
  for (const [name, bytes] of inputs) {
    if (name.endsWith('package.json')) {
      const pkg = json(bytes);
      check(typeof pkg.name === 'string' && npmName.test(pkg.name)
        && (pkg.version === undefined || typeof pkg.version === 'string' && semver.test(pkg.version)), 'invalid-package-version');
      workspacePackages[name] = { name: pkg.name, version: pkg.version ?? null };
    } else if (name.endsWith('/go.mod')) {
      const match = /^module\s+([A-Za-z0-9_.\/-]+)\s*$/m.exec(decoder.decode(bytes));
      check(match && safeRelative(match[1]) && !modules.has(match[1]), 'invalid-go-module');
      modules.set(match[1], path.posix.dirname(name));
    } else if (name.endsWith('.sum')) {
      for (const line of decoder.decode(bytes).trim().split(/\r?\n/).filter(Boolean)) {
        const [module, version, sum, ...rest] = line.split(/\s+/);
        check(safeRelative(module) && version && goSum.test(sum) && rest.length === 0, 'invalid-go-sum');
        sums.add(`${module} ${version} ${sum}`);
      }
    }
  }
  return { inputs: inputDigests, workspacePackages,
    pnpm: { lockfileVersion: lock.lockfileVersion, packages }, modules, sums };
}

function goBinary(file, bytes, artifact, toolchain, dependencies) {
  check(bytes.length >= 20 && bytes.subarray(0, 4).equals(Buffer.from([0x7f, 0x45, 0x4c, 0x46]))
    && bytes[4] === 2 && bytes[5] === 1 && bytes.readUInt16LE(18) === 183, 'go-elf-platform-mismatch');
  const pinned = path.join(os.homedir(), '.local/share/mise/installs/go/1.27/bin/go');
  const go = process.env.GO || (fs.existsSync(pinned) ? pinned : 'go');
  const info = json(localCommand(go, ['version', '-m', '-json', file]));
  const settings = new Map(info.Settings?.map(setting => [setting.Key, setting.Value]));
  check(info.GoVersion === `go${toolchain.go}` && settings.get('GOOS') === 'linux'
    && settings.get('GOARCH') === 'arm64' && settings.get('CGO_ENABLED') === '0'
    && settings.get('-trimpath') === 'true', 'go-build-version-or-platform-mismatch');

  const moduleDir = artifact.source.split('/dist/')[0];
  const module = [...dependencies.modules].find(([, dir]) => dir === moduleDir)?.[0];
  const command = path.posix.basename(artifact.source);
  // T24 builds the Vault from its internal command, and the two runtimes from module roots.
  let expected = module;
  if (moduleDir.startsWith('services/')) {
    expected += command === 'vault' ? '/internal/secrets/cmd/vault' : `/cmd/${command}`;
  }
  check(module && info.Main?.Path === module && info.Path === expected, 'go-command-mismatch');
  const linked = {};
  for (const dep of info.Deps ?? []) {
    check(safeRelative(dep.Path) && !Object.hasOwn(linked, dep.Path), 'invalid-linked-module');
    const workspaceDir = dependencies.modules.get(dep.Path);
    if (workspaceDir) {
      check(!dep.Sum && (dep.Version === '(devel)' || dep.Version === 'v0.0.0'), 'workspace-module-mismatch');
      if (dep.Replace) {
        const replacement = dep.Replace.Path;
        check(typeof replacement === 'string' && !path.posix.isAbsolute(replacement) && !replacement.includes('\\')
          && [path.posix.normalize(replacement), path.posix.normalize(path.posix.join(moduleDir, replacement))].includes(workspaceDir)
          && !dep.Replace.Sum && (!dep.Replace.Version || dep.Replace.Version === '(devel)'), 'workspace-replacement-mismatch');
      }
      linked[dep.Path] = { version: dep.Version, workspace: workspaceDir };
    } else {
      check(!dep.Replace && typeof dep.Version === 'string' && dep.Version.startsWith('v')
        && semver.test(dep.Version.slice(1)) && goSum.test(dep.Sum)
        && dependencies.sums.has(`${dep.Path} ${dep.Version} ${dep.Sum}`), 'unlocked-linked-module');
      linked[dep.Path] = { version: dep.Version, sum: dep.Sum };
    }
  }
  return { goVersion: info.GoVersion, command: info.Path, modules: linked };
}

function candidate(sha, directory) {
  const source = snapshot(sha);
  const layoutBytes = source.read('deploy/v1/layout.json');
  const layout = json(layoutBytes);
  const release = layout.release;
  check(layout.layoutVersion === 1 && release.platform === platform && release.manifest === 'manifest.json'
    && equal([...release.manifestFields].sort(), [...manifestFields].sort()), 'unsupported-release-layout');
  check(equal(Object.keys(release.toolchain).sort(), ['go', 'node', 'pnpm'])
    && semver.test(release.toolchain.go) && semver.test(release.toolchain.pnpm)
    && /^[0-9]+\.[0-9]+\.x$/.test(release.toolchain.node), 'invalid-toolchain-lock');
  check(fs.lstatSync(directory).isDirectory(), 'regular-release-directory-required');
  directory = fs.realpathSync(directory);
  const inventory = Object.fromEntries(releaseFiles(directory));
  const manifestBytes = readRegular(path.join(directory, 'manifest.json'), 0o644);
  const manifest = json(manifestBytes);
  check(equal(Object.keys(manifest).sort(), [...manifestFields].sort()) && manifest.layoutVersion === 1
    && manifest.sha === sha && manifest.platform === platform, 'manifest-identity-mismatch');
  const images = Object.fromEntries(Object.entries(release.images).map(([name, image]) => {
    check(digestPattern.test(image.id) && typeof image.ref === 'string'
      && /^[A-Za-z0-9._/-]+:[A-Za-z0-9._-]+$/.test(image.ref), 'invalid-image-lock');
    return [name, { ref: image.ref, id: image.id }];
  }));
  check(equal(manifest.images, Object.fromEntries(Object.entries(images).map(([name, image]) => [name, image.id]))),
    'manifest-images-mismatch');

  const required = new Map();
  const web = [];
  const binaries = new Map();
  const contracts = new Map();
  for (const artifact of Object.values(release.artifacts)) {
    const name = artifact.path.replace(/\/$/, '');
    check(safeRelative(name), 'invalid-layout-path');
    if (name.startsWith('web/')) {
      web.push(name);
      required.set(name + '/index.html', { mode: 0o644 });
    } else if (name.startsWith('cli/')) {
      required.set(name + '/index.js', { mode: 0o755 });
    } else {
      required.set(name, { mode: 0o755 });
      binaries.set(name, artifact);
    }
  }
  for (const database of Object.values(layout.databases)) {
    for (const leaf of ['migrations/V1__init.sql', 'manifest.json']) {
      const name = `${database.releaseDir}/${leaf}`;
      required.set(name, { mode: 0o644, source: source.read(`${database.sourceDir}/${leaf}`) });
    }
  }
  for (const name of source.names.filter(name => name.startsWith(release.contracts))) {
    const bytes = source.read(name);
    required.set(name, { mode: 0o644, source: bytes });
    contracts.set(name, bytes);
  }
  const dependencies = dependencyInputs(source, release.toolchain);
  const expectedVersions = contractVersions(contracts);
  check(equal(manifest.contractVersions, expectedVersions), 'contract-versions-mismatch');

  const names = Object.keys(inventory).filter(name => name !== 'manifest.json').sort();
  const observed = new Set(names);
  check([...required.keys()].every(name => observed.has(name))
    && equal(Object.keys(manifest.files).sort(), names), 'artifact-inventory-mismatch');
  for (const name of names) {
    check(required.has(name) || web.some(root => name.startsWith(root + '/assets/')
      && /\.(?:js|css|svg|png|jpe?g|gif|webp|avif|ico|woff2?|ttf|otf)$/i.test(name)), 'unexpected-artifact');
  }
  const files = {};
  const goBinaries = {};
  for (const name of names) {
    const rule = required.get(name);
    const file = path.join(directory, name);
    const bytes = readRegular(file, rule?.mode ?? 0o644);
    files[name] = sha256(bytes);
    check(files[name] === manifest.files[name], 'artifact-digest-mismatch');
    check(!rule?.source || bytes.equals(rule.source), 'artifact-source-mismatch');
    checkContent(bytes);
    if (binaries.has(name)) {
      goBinaries[name] = goBinary(file, bytes, binaries.get(name), release.toolchain, dependencies);
    }
  }
  check(equal(Object.fromEntries(releaseFiles(directory)), inventory)
    && manifestBytes.equals(readRegular(path.join(directory, 'manifest.json'), 0o644)), 'release-changed-during-check');
  const record = {
    format: 'airedale-v1-rc/1', sha, platform, layoutVersion: layout.layoutVersion,
    layoutSha256: sha256(layoutBytes), manifestSha256: sha256(manifestBytes),
    files, images, contractVersions: expectedVersions, toolchain: release.toolchain,
    artifacts: Object.fromEntries(Object.entries(release.artifacts).map(([name, artifact]) => [name, artifact.path])),
    dependencies: {
      inputs: dependencies.inputs, workspacePackages: dependencies.workspacePackages,
      pnpm: dependencies.pnpm, goBinaries,
    },
  };
  const bytes = Buffer.from(sortedJSON(record, 2) + '\n');
  checkContent(bytes);
  return { bytes, rcId: `sha256:${sha256(bytes)}`, manifestSha256: record.manifestSha256 };
}

function main([action, ...args]) {
  if (action === 'scan' && args.length > 0) {
    for (const file of args) {
      check(!riskyName(path.basename(file)), 'unsafe-evidence-filename');
      checkContent(readRegular(file), true);
    }
    console.log(JSON.stringify({ result: 'scan-passed', files: args.length }));
    return;
  }
  check((action === 'freeze' && args.length === 3) || (action === 'verify' && args.length === 4), 'usage');
  const [sha, directory, recordFile, expectedId] = args;
  let frozen;
  if (action === 'verify') {
    check(digestPattern.test(expectedId), 'expected-rc-id-required');
    frozen = readRegular(recordFile);
    check(`sha256:${sha256(frozen)}` === expectedId, 'frozen-rc-id-mismatch');
  }
  const result = candidate(sha, directory);
  if (action === 'freeze') {
    const relative = path.relative(fs.realpathSync(directory), fs.realpathSync(path.dirname(recordFile)));
    check(relative === '..' || relative.startsWith('..' + path.sep) || path.isAbsolute(relative),
      'rc-record-must-be-outside-release');
    fs.writeFileSync(recordFile, result.bytes, { flag: 'wx', mode: 0o600 });
  } else {
    check(result.rcId === expectedId && result.bytes.equals(frozen), 'candidate-rc-mismatch');
  }
  console.log(JSON.stringify({ result: action === 'freeze' ? 'frozen' : 'matched',
    sha, rcId: result.rcId, manifestSha256: result.manifestSha256 }));
}

process.umask(0o077);
try {
  main(process.argv.slice(2));
} catch (error) {
  // Never echo candidate paths, environment values, parser errors or subprocess output.
  const code = error instanceof Rejected ? error.message : 'invalid-or-unreadable-input';
  console.error(JSON.stringify({ result: 'rejected', reason: code }));
  process.exitCode = code === 'usage' ? 2 : 1;
}
