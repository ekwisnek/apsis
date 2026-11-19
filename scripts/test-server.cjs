// Playwright owns this process. It refuses existing accounts and never pulls.
const {spawn, spawnSync} = require('node:child_process');
const path = require('node:path');
const fs = require('node:fs');
const root = path.resolve(__dirname, '..');
require('./test-database.cjs');
const binary = process.env.APSIS_TEST_BINARY || path.join(root, 'bin/apsis-test');
const env = {...process.env, DATABASE_URL: process.env.APSIS_TEST_DATABASE_URL, APSIS_AUTH_COOKIE_SECURE: 'false', APSIS_INVESTIGATION_MAX_COUNT: '100', APSIS_INVESTIGATION_MAX_BYTES: '268435456'};
for (const name of ['APSIS_ALERT_FILE', 'APSIS_SCHEDULE_FILE', 'APSIS_RETENTION_FILE', 'APSIS_SNAPSHOT_DIR']) delete env[name];
const port = Number(process.env.APSIS_TEST_PORT || 18080);
if (!Number.isInteger(port) || port < 1024 || port > 65535) throw new Error('Invalid APSIS_TEST_PORT');
const fixtureDir = path.join(root, 'test-results', 'fixtures');
fs.mkdirSync(fixtureDir, {recursive: true});
// Cesium and Playwright need native animation-frame timing. Give the synthetic
// elements fresh epochs instead of replacing the browser's global clock.
const fixtureEpoch = Date.parse('2026-11-13T18:04:46.804800Z');
const runEpoch = Date.now();
for (const name of ['omm.ndjson', 'omm-older.ndjson']) {
  const rows = fs.readFileSync(path.join(root, 'internal/catalog/testdata', name), 'utf8').trim().split('\n').map(line => {
    const row = JSON.parse(line);
    const original = Date.parse(row.EPOCH.endsWith('Z') ? row.EPOCH : row.EPOCH + 'Z');
    row.EPOCH = new Date(runEpoch + original - fixtureEpoch).toISOString();
    return JSON.stringify(row);
  });
  fs.writeFileSync(path.join(fixtureDir, name), rows.join('\n') + '\n');
}
function run(args, input) {
  const result = spawnSync(binary, args, {env, cwd: root, input, encoding: 'utf8', stdio: ['pipe', 'pipe', 'pipe']});
  if (result.error || result.status !== 0) throw new Error(`Fixture command failed: ${args[0]}\n${result.error || result.stderr}`);
}
// Bootstrap fails on any existing account. This prevents reusing another app's
// database or a previous E2E run. Recreate the disposable DB before another run.
run(['account-bootstrap', '--username', 'browser-admin'], 'browser fixture administrator password\n');
for (const [kind, file, source] of [
  ['omm', 'omm-older.ndjson', 'ci-gp'],
  ['omm', 'omm.ndjson', 'ci-gp'],
  ['satcat', 'satcat.csv', 'ci-satcat'],
  ['gcat', 'gcat.tsv', 'ci-gcat'],
]) run(['import', '--kind', kind, '--file', kind === 'omm' ? path.join(fixtureDir, file) : `internal/catalog/testdata/${file}`, '--source', source]);
// Synthetic source responses follow the moving OMM fixture epoch, offline.
const weatherTime = new Date(runEpoch).toISOString();
const weatherBulletin = `Space Weather Message Code: WARK05\nSerial Number: 100\n\nWARNING: CI synthetic geomagnetic warning\n`;
for (const [kind, body] of [
  ['gfz-kp', {metadata:{source:'Synthetic GFZ fixture',license:'CC BY 4.0'},datetime:[weatherTime],Kp:[6.333],status:['def']}],
  ['noaa-alerts', [{product_id:'K05W',issue_datetime:weatherTime,message:weatherBulletin}]],
]) {
  const file = path.join(fixtureDir, `${kind}.json`);
  fs.writeFileSync(file, JSON.stringify(body));
  run(['import','--kind',kind,'--file',file,'--source',`ci-${kind}`]);
}
// Catalog metadata fixtures remain a separate attributed SatNOGS dataset.
for (const kind of ['satnogs-satellites','satnogs-transmitters']) {
 run(['import','--kind',kind,'--file',`internal/catalog/testdata/${kind}.json`,'--source',`ci-${kind}`]);
}
// Hand-authored synthetic DISCOS data only; never use account-owned responses in CI.
const discosPage=fs.readFileSync(path.join(root,'internal/catalog/testdata/discos-page.json'));
const discosFile=path.join(fixtureDir,'discos-private.json');
fs.writeFileSync(discosFile,JSON.stringify({format:'apsis-private-discos-pages-v1',pages:[discosPage.toString('base64')]}),{mode:0o600});
run(['import','--kind','discos','--file',discosFile,'--source','ci-discos']);
const server = spawn(binary, ['serve', '--addr', `127.0.0.1:${port}`], {env, cwd: root, stdio: ['ignore', 'pipe', 'pipe']});
const log = fs.createWriteStream(path.join(root, 'test-results/e2e-server.log'), {flags: 'w'});
server.stdout.pipe(log); server.stderr.pipe(log, {end: false});
server.stdout.pipe(process.stdout); server.stderr.pipe(process.stderr);
for (const signal of ['SIGTERM', 'SIGINT']) process.on(signal, () => server.kill(signal));
server.on('error', error => {console.error(error);process.exitCode = 1;log.end();});
server.on('exit', (code, signal) => {log.end();process.exitCode = signal ? 0 : (code ?? 1);});
