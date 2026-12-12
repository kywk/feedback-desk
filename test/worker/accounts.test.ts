import { applyD1Migrations } from 'cloudflare:test';
import { env } from 'cloudflare:workers';
import { describe, expect, it } from 'vitest';
import { hashPassword, hmac, seal } from '../../src/worker/lib/crypto';
import type { ClientAccount, Developer } from '../../src/worker/lib/models';
import { selfSetPasswordProblems } from '../../src/shared/password';
import { api, Browser, seedClientAccount, seedDeveloper, seedProject, seedReport, seedToken, unique, type SeededProject } from './helpers';

const JSON_HEADERS = { accept: 'application/json' };
const STRONG = 'Vq7#mZp2!wLx9@Rt';

async function login(seeded: SeededProject, username: string, password: string, browser = new Browser()): Promise<Browser> {
    const response = await browser.loginAs(seeded.project.slug, username, password);
    expect(response.status).toBe(302);
    return browser;
}

async function conversations(browser: Browser, seeded: SeededProject) {
    const response = await browser.get(`/p/${seeded.project.slug}/conversations`, JSON_HEADERS);
    expect(response.status).toBe(200);
    return response.json<{ items: Array<{ id: string; unread: number; creator: string }>; unread_total: number }>();
}

async function teamMessage(seeded: SeededProject, publicId: string, body: string): Promise<void> {
    const { developer } = await seedDeveloper();
    const token = await seedToken(developer);
    expect((await api('POST', `/projects/${seeded.project.slug}/reports/${publicId}/messages`, token, { body })).status).toBe(200);
}

/** Changes the browser's own password through the two-step page. */
async function changePassword(browser: Browser, slug: string, current: string, next: string, confirmation = next): Promise<Response> {
    const verify = await browser.post(`/p/${slug}/account/verify`, { current_password: current });
    if (verify.status !== 303) {
        return verify;
    }
    return browser.post(`/p/${slug}/account/password`, { new_password: next, new_password_confirmation: confirmation });
}

async function clientRow(id: number): Promise<ClientAccount> {
    return (await env.DB.prepare('SELECT * FROM client_accounts WHERE id = ?').bind(id).first<ClientAccount>()) as ClientAccount;
}

async function developerRow(id: number): Promise<Developer> {
    return (await env.DB.prepare('SELECT * FROM developers WHERE id = ?').bind(id).first<Developer>()) as Developer;
}

it('installs only the final schema and preserves read state on repeated setup', async () => {
    expect(env.TEST_MIGRATIONS.map(({ name }) => name)).toEqual(['0001_init.sql']);
    const { project } = await seedProject();
    const { report } = await seedReport(project);
    expect(report).toMatchObject({ owner_last_read_at: null, client_last_read_at: report.created_at, report_revision: 1 });
    expect(project).toMatchObject({ chat_version_owner: 0, chat_version_client: 0 });
    expect(project).not.toHaveProperty('client_username');
    expect(project).not.toHaveProperty('client_password_hash');
    const at = new Date().toISOString();
    await env.DB.prepare('UPDATE reports SET owner_last_read_at = ? WHERE id = ?').bind(at, report.id).run();
    await applyD1Migrations(env.DB, env.TEST_MIGRATIONS);
    expect(await env.DB.prepare('SELECT * FROM reports WHERE id = ?').bind(report.id).first()).toEqual({ ...report, owner_last_read_at: at });
    expect((await env.DB.prepare('PRAGMA foreign_key_check').all()).results).toEqual([]);
});

describe('client password grants', () => {
    it('rejects a password grant without an account id even when the old fingerprint matches', async () => {
        const seeded = await seedProject({ clientUsername: unique('teacher'), clientPassword: 'client-password-1234567' });
        const secret = env.APP_SECRET;
        const fingerprint = await hmac(secret, `${seeded.project.id}|client|password|${seeded.clientAccount!.password_hash}`);
        const cookie = await seal(secret, 'fd_auth', { p: { [seeded.project.id]: { c: { s: 'password', f: fingerprint, e: Math.floor(Date.now() / 1000) + 3600 } } }, r: [] });
        const browser = new Browser();
        browser.cookies.set('fd_auth', cookie);
        expect((await browser.get(`/p/${seeded.project.slug}?tab=all`)).status).toBe(302);
    });
});

describe('client accounts', () => {
    it('signs in each client separately and shows who created each report and message', async () => {
        const seeded = await seedProject({ clientName: '陳老師' });
        const amy = await seedClientAccount(seeded.project, unique('amy'), 'amy-password-1234567', '林小美');
        const ben = await seedClientAccount(seeded.project, unique('ben'), 'ben-password-1234567', '張大文');
        const amyBrowser = await login(seeded, amy.account.username, amy.password);
        const benBrowser = await login(seeded, ben.account.username, ben.password);

        expect((await amyBrowser.post(`/p/${seeded.project.slug}/reports`, { 'issues[0][title]': '小美的單', 'issues[0][description]': 'd' })).status).toBe(302);
        const report = (await env.DB.prepare('SELECT * FROM reports WHERE project_id = ? AND title = ?').bind(seeded.project.id, '小美的單').first<{ public_id: string; creator_client_account_id: number }>())!;
        expect(report.creator_client_account_id).toBe(amy.account.id);

        expect((await benBrowser.post(`/p/${seeded.project.slug}/reports/${report.public_id}/messages`, { body: '大文補充' }, JSON_HEADERS)).status).toBe(201);
        const message = await env.DB.prepare('SELECT author_client_account_id, author_name FROM messages WHERE report_id = (SELECT id FROM reports WHERE public_id = ?)').bind(report.public_id).first();
        expect(message).toEqual({ author_client_account_id: ben.account.id, author_name: '張大文' });

        // Both clients see the report, with its creator; the team sees it too.
        const benPortal = await (await benBrowser.get(`/p/${seeded.project.slug}?tab=all`)).text();
        expect(benPortal).toContain('小美的單');
        expect(benPortal).toContain('林小美');
        expect((await conversations(benBrowser, seeded)).items.find((item) => item.id === report.public_id)?.creator).toBe('林小美');
        const page = await (await benBrowser.get(`/p/${seeded.project.slug}/reports/${report.public_id}`)).text();
        expect(page).toContain('data-report-creator="true">林小美</dd>');
        expect(page).toContain('張大文');
        const owner = await new Browser().asOwner(seeded);
        const ownerPortal = await (await owner.get(`/p/${seeded.project.slug}?tab=all&creator=client:${amy.account.id}`)).text();
        expect(ownerPortal).toContain('小美的單');
        // The header bell lists 大文's unread message on it; only the list itself is filtered.
        const filtered = (await (await owner.get(`/p/${seeded.project.slug}?tab=all&creator=client:${ben.account.id}`)).text()).replace(/<details[^>]*data-notification-bell[\s\S]*?<\/details>/, '');
        expect(filtered).not.toContain('小美的單');

        // A renamed account shows its new name on what it wrote before.
        expect((await amyBrowser.post(`/p/${seeded.project.slug}/account/name`, { name: '林美美' })).status).toBe(303);
        expect(await (await benBrowser.get(`/p/${seeded.project.slug}/reports/${report.public_id}`)).text()).toContain('data-report-creator="true">林美美</dd>');
        expect((await clientRow(amy.account.id)).username).toBe(amy.account.username);
    });

    it('counts unread replies per client account', async () => {
        const seeded = await seedProject();
        const amy = await seedClientAccount(seeded.project, unique('amy'), 'amy-password-1234567', undefined, { createdAt: '2026-01-01T00:00:00.000Z' });
        const ben = await seedClientAccount(seeded.project, unique('ben'), 'ben-password-1234567', undefined, { createdAt: '2026-01-01T00:00:00.000Z' });
        const { report } = await seedReport(seeded.project, { title: '共用單' });
        const amyBrowser = await login(seeded, amy.account.username, amy.password);
        const benBrowser = await login(seeded, ben.account.username, ben.password);
        await teamMessage(seeded, report.public_id, '團隊回覆');

        expect((await conversations(amyBrowser, seeded)).items[0].unread).toBe(1);
        expect((await conversations(benBrowser, seeded)).items[0].unread).toBe(1);
        expect((await amyBrowser.get(`/p/${seeded.project.slug}/reports/${report.public_id}`)).status).toBe(200);
        expect((await conversations(amyBrowser, seeded)).items[0].unread).toBe(0);
        expect((await conversations(benBrowser, seeded)).items[0].unread).toBe(1);
    });

    it('keeps client accounts to their own project', async () => {
        const first = await seedProject();
        const second = await seedProject();
        const amy = await seedClientAccount(first.project, unique('amy'));
        expect((await new Browser().loginAs(second.project.slug, amy.account.username, amy.password)).status).toBe(422);
        const browser = await login(first, amy.account.username, amy.password);
        expect((await browser.get(`/p/${second.project.slug}?tab=all`)).status).toBe(302);
        const { report } = await seedReport(second.project);
        expect((await browser.get(`/p/${second.project.slug}/reports/${report.public_id}`)).status).toBe(302);
    });

    it('lets the team create, list, disable and delete client accounts with unique login names', async () => {
        const seeded = await seedProject();
        const { developer } = await seedDeveloper();
        const token = await seedToken(developer);
        const base = `/projects/${seeded.project.slug}/clients`;
        const username = unique('Amy');
        const created = await (await api('POST', base, token, { username, name: '林小美' })).json<{ password: string; account: { name: string } }>();
        expect(created.account.name).toBe('林小美');
        expect(created.password).toMatch(/^[A-Za-z0-9]{24}$/);
        expect((await api('POST', base, token, { username: username.toUpperCase() })).status).toBe(409);
        expect((await api('POST', base, token, { username: developer.username })).status).toBe(409);
        expect((await api('POST', '/developers', token, { username })).status).toBe(409);
        const listed = await (await api('GET', base, token)).json<{ clients: Array<{ username: string; disabled: boolean }> }>();
        expect(listed.clients.map((item) => item.username)).toEqual([username]);

        const browser = await login(seeded, username, created.password);
        expect((await api('POST', `${base}/${username}/disable`, token)).status).toBe(200);
        expect((await browser.get(`/p/${seeded.project.slug}?tab=all`)).status).toBe(302);
        expect((await new Browser().loginAs(seeded.project.slug, username, created.password)).status).toBe(422);
        expect((await api('POST', `${base}/${username}/enable`, token)).status).toBe(200);
        expect((await api('DELETE', `${base}/${username}`, token)).status).toBe(200);
        expect((await new Browser().loginAs(seeded.project.slug, username, created.password)).status).toBe(422);
    });
});

describe('passwords people choose', () => {
    it('refuses obviously weak passwords', () => {
        expect(selfSetPasswordProblems('short-pass', 'amy')).toEqual(['密碼至少要 16 個字。']);
        expect(selfSetPasswordProblems('aaaaaaaaaaaaaaaa', 'amy')[0]).toContain('同一個字');
        expect(selfSetPasswordProblems('abcabcabcabcabcabc', 'amy')[0]).toContain('同一小段');
        expect(selfSetPasswordProblems('abcdefghijklmnopq', 'amy')[0]).toContain('連續');
        expect(selfSetPasswordProblems('9876543210987654'.slice(0, 10) + 'zyxwvu', 'amy')).toEqual([]);
        expect(selfSetPasswordProblems('my-name-is-amy-and-more', 'Amy')[0]).toContain('包含帳號');
        expect(selfSetPasswordProblems(' leading-space-password', 'amy')[0]).toContain('空白');
        expect(selfSetPasswordProblems(STRONG, 'amy')).toEqual([]);
    });

    it('lets a client change their own password; other sessions end and the team cannot reset it', async () => {
        const seeded = await seedProject();
        const amy = await seedClientAccount(seeded.project, unique('amy'), 'amy-password-1234567');
        await env.DB.prepare('UPDATE projects SET login_prefill_username = ?, login_prefill_password = ? WHERE id = ?').bind(amy.account.username, amy.password, seeded.project.id).run();
        const here = await login(seeded, amy.account.username, amy.password);
        const elsewhere = await login(seeded, amy.account.username, amy.password);
        const slug = seeded.project.slug;

        expect((await here.post(`/p/${slug}/account/password`, { new_password: STRONG, new_password_confirmation: STRONG })).status).toBe(422);
        const wrong = await changePassword(here, slug, 'not-the-password', STRONG);
        expect(wrong.status).toBe(422);
        expect(await wrong.text()).toContain('目前的密碼不正確');
        expect((await changePassword(here, slug, amy.password, 'aaaaaaaaaaaaaaaaaaaa')).status).toBe(422);
        expect((await here.post(`/p/${slug}/account/password`, { new_password: STRONG, new_password_confirmation: `${STRONG}x` })).status).toBe(422);
        expect((await here.post(`/p/${slug}/account/password`, { new_password: STRONG, new_password_confirmation: STRONG })).status).toBe(303);

        expect((await here.get(`/p/${slug}?tab=all`)).status).toBe(200);
        expect((await elsewhere.get(`/p/${slug}?tab=all`)).status).toBe(302);
        expect((await new Browser().loginAs(slug, amy.account.username, amy.password)).status).toBe(422);
        expect((await new Browser().loginAs(slug, amy.account.username, STRONG)).status).toBe(302);
        const row = await clientRow(amy.account.id);
        expect(row.password_set_by_self).toBe(1);
        expect(row.password_hash).toMatch(/^pbkdf2_sha256\$10000\$/);
        const project = await env.DB.prepare('SELECT login_prefill_username, login_prefill_password FROM projects WHERE id = ?').bind(seeded.project.id).first();
        expect(project).toEqual({ login_prefill_username: null, login_prefill_password: null });

        const { developer } = await seedDeveloper();
        const token = await seedToken(developer);
        const reset = await api('POST', `/projects/${slug}/clients/${amy.account.username}/reset`, token);
        expect(reset.status).toBe(409);
        expect((await reset.json<{ error: string; message: string }>()).message).toContain('本人自己設定');
        expect((await api('POST', `/projects/${slug}/client-account`, token, { username: amy.account.username })).status).toBe(404);
        expect((await api('DELETE', `/projects/${slug}/clients/${amy.account.username}`, token)).status).toBe(409);
        expect((await api('POST', `/projects/${slug}/clients/${amy.account.username}/disable`, token)).status).toBe(200);

        // The holder can still change it again; recovery (D1 directly) puts it back to generated.
        await api('POST', `/projects/${slug}/clients/${amy.account.username}/enable`, token);
        const again = await login(seeded, amy.account.username, STRONG);
        expect((await changePassword(again, slug, STRONG, 'Another#Strong-Pass-42')).status).toBe(303);
        await env.DB.prepare('UPDATE client_accounts SET password_hash = ?, password_set_by_self = 0 WHERE id = ?').bind(await hashPassword('recovered-password-123456'), amy.account.id).run();
        expect((await again.get(`/p/${slug}?tab=all`)).status).toBe(302);
        expect((await api('POST', `/projects/${slug}/clients/${amy.account.username}/reset`, token)).status).toBe(200);
    });

    it('lets a team member change their own password, revoking their API tokens', async () => {
        const seeded = await seedProject();
        const { developer, password } = await seedDeveloper();
        const ownToken = await seedToken(developer);
        const here = await login(seeded, developer.username, password);
        const elsewhere = await login(seeded, developer.username, password);
        const slug = seeded.project.slug;

        const done = await changePassword(here, slug, password, STRONG);
        expect(done.status).toBe(303);
        const page = await (await here.get(`/p/${slug}/account`)).text();
        expect(page).toContain('API token 也已撤銷');
        expect((await here.get(`/p/${slug}?tab=all`)).status).toBe(200);
        expect((await elsewhere.get(`/p/${slug}?tab=all`)).status).toBe(302);
        expect((await api('GET', '/me', ownToken)).status).toBe(401);
        expect((await developerRow(developer.id)).password_set_by_self).toBe(1);

        const other = await seedDeveloper();
        const otherToken = await seedToken(other.developer);
        const reset = await api('POST', `/developers/${developer.username}/reset`, otherToken, {});
        expect(reset.status).toBe(409);
        expect((await api('DELETE', `/developers/${developer.username}`, otherToken)).status).toBe(409);
        expect((await api('POST', `/developers/${developer.username}/disable`, otherToken)).status).toBe(200);
    });

    it('asks for the current password again after five minutes and limits wrong guesses', async () => {
        const seeded = await seedProject();
        const amy = await seedClientAccount(seeded.project, unique('amy'), 'amy-password-1234567');
        const browser = await login(seeded, amy.account.username, amy.password, new Browser('10.77.1.1'));
        for (let i = 0; i < 5; i++) {
            expect((await browser.post(`/p/${seeded.project.slug}/account/verify`, { current_password: `wrong-${i}` })).status).toBe(422);
        }
        expect((await browser.post(`/p/${seeded.project.slug}/account/verify`, { current_password: amy.password })).status).toBe(429);
    });

    it('accepts stored hashes with different iteration counts', async () => {
        const seeded = await seedProject();
        const slow = await seedClientAccount(seeded.project, unique('slow'));
        await env.DB.prepare('UPDATE client_accounts SET password_hash = ? WHERE id = ?').bind(await hashPassword(slow.password, 20_000), slow.account.id).run();
        const fast = await seedClientAccount(seeded.project, unique('fast'));
        await env.DB.prepare('UPDATE client_accounts SET password_hash = ? WHERE id = ?').bind(await hashPassword(fast.password, 1_000), fast.account.id).run();
        expect((await new Browser().loginAs(seeded.project.slug, slow.account.username, slow.password)).status).toBe(302);
        expect((await new Browser().loginAs(seeded.project.slug, fast.account.username, fast.password)).status).toBe(302);
        const browser = await login(seeded, slow.account.username, slow.password);
        expect((await changePassword(browser, seeded.project.slug, slow.password, STRONG)).status).toBe(303);
        expect((await clientRow(slow.account.id)).password_hash).toMatch(/^pbkdf2_sha256\$10000\$/);
    });

    it('shows entry-link logins that there is no account to change', async () => {
        const seeded = await seedProject();
        const browser = await new Browser().asClient(seeded);
        const page = await (await browser.get(`/p/${seeded.project.slug}/account`)).text();
        expect(page).toContain('專屬連結登入');
        expect((await browser.post(`/p/${seeded.project.slug}/account/verify`, { current_password: 'x' })).status).toBe(403);
        expect(await (await browser.get(`/p/${seeded.project.slug}?tab=all`)).text()).not.toContain('data-account-link');
    });
});

describe('review follow-ups', () => {
    it('keeps a publicly prefilled demo account from being taken over', async () => {
        const vars = { FEEDBACK_LOGIN_PREFILL_ENABLED: 'true' };
        const seeded = await seedProject();
        const demo = await seedClientAccount(seeded.project, unique('demo'));
        await env.DB.prepare('UPDATE projects SET login_prefill_username = ?, login_prefill_password = ? WHERE id = ?').bind(demo.account.username, demo.password, seeded.project.id).run();
        const browser = new Browser(undefined, vars);
        expect((await browser.loginAs(seeded.project.slug, demo.account.username, demo.password)).status).toBe(302);
        const refused = await browser.post(`/p/${seeded.project.slug}/account/verify`, { current_password: demo.password });
        expect(refused.status).toBe(403);
        expect(await refused.text()).toContain('示範帳號');
        expect((await clientRow(demo.account.id)).password_set_by_self).toBe(0);
    });

    it('lets an account change its password when only its username is prefilled', async () => {
        const vars = { FEEDBACK_LOGIN_PREFILL_ENABLED: 'true' };
        const seeded = await seedProject();
        const holder = await seedClientAccount(seeded.project, unique('half'));
        await env.DB.prepare('UPDATE projects SET login_prefill_username = ?, login_prefill_password = NULL WHERE id = ?').bind(holder.account.username, seeded.project.id).run();
        const browser = new Browser(undefined, vars);
        expect((await browser.loginAs(seeded.project.slug, holder.account.username, holder.password)).status).toBe(302);
        expect(await (await browser.get(`/p/${seeded.project.slug}/account`)).text()).not.toContain('公開預填的示範帳號');
        const verified = await browser.post(`/p/${seeded.project.slug}/account/verify`, { current_password: holder.password });
        expect(verified.status).not.toBe(403);
        expect(await verified.text()).not.toContain('示範帳號');
    });

    it('keeps the teacher prefill when only the developer prefill is switched off', async () => {
        const vars = { FEEDBACK_LOGIN_PREFILL_ENABLED: 'true', FEEDBACK_OWNER_LOGIN_PREFILL_ENABLED: 'false', FEEDBACK_OWNER_LOGIN_PREFILL_USERNAME: 'admin', FEEDBACK_OWNER_LOGIN_PREFILL_PASSWORD: 'owner-secret' };
        const seeded = await seedProject();
        await env.DB.prepare('UPDATE projects SET login_prefill_username = ?, login_prefill_password = ? WHERE id = ?').bind('teacher', 'teacher-secret', seeded.project.id).run();
        const browser = new Browser(undefined, vars);
        const client = await (await browser.get(`/p/${seeded.project.slug}/login`)).text();
        expect(client).toContain('teacher-secret');
        const owner = await (await browser.get(`/owner/${seeded.project.slug}/login`)).text();
        expect(owner).not.toContain('owner-secret');
        expect(owner).not.toContain('value="admin"');
    });

    it('answers a lost claim race with 409 instead of an error page', async () => {
        const seeded = await seedProject();
        const { report } = await seedReport(seeded.project);
        const alex = await seedDeveloper();
        const bea = await seedDeveloper();
        const alexBrowser = await login(seeded, alex.developer.username, alex.password);
        const beaBrowser = await login(seeded, bea.developer.username, bea.password);
        expect((await alexBrowser.post(`/p/${seeded.project.slug}/reports/${report.public_id}/claim`, { action: 'claim' })).status).toBe(302);
        // Bea's page still offered "認領"; the claim now belongs to Alex.
        expect((await beaBrowser.post(`/p/${seeded.project.slug}/reports/${report.public_id}/claim`, { action: 'claim' })).status).toBe(409);
        expect((await beaBrowser.post(`/p/${seeded.project.slug}/reports/${report.public_id}/claim`, { action: 'release' })).status).toBe(409);
        expect((await beaBrowser.post(`/p/${seeded.project.slug}/reports/${report.public_id}/claim`, { action: 'takeover' })).status).toBe(302);
        const row = await env.DB.prepare('SELECT claimed_by_developer_id FROM reports WHERE id = ?').bind(report.id).first();
        expect(row).toEqual({ claimed_by_developer_id: bea.developer.id });
    });

    it('frees the claim of a deleted team account so others can claim it', async () => {
        const seeded = await seedProject();
        const { report } = await seedReport(seeded.project);
        const gone = await seedDeveloper();
        const admin = await seedDeveloper();
        const adminToken = await seedToken(admin.developer);
        expect((await api('POST', `/projects/${seeded.project.slug}/reports/${report.public_id}/claim`, await seedToken(gone.developer), {})).status).toBe(200);
        expect((await api('DELETE', `/developers/${gone.developer.username}`, adminToken)).status).toBe(200);
        expect((await api('POST', `/projects/${seeded.project.slug}/reports/${report.public_id}/claim`, adminToken, {})).status).toBe(200);
        // A claim left without its account (older data) can be claimed too.
        await env.DB.prepare('UPDATE reports SET claimed_by_developer_id = NULL WHERE id = ?').bind(report.id).run();
        expect((await api('POST', `/projects/${seeded.project.slug}/reports/${report.public_id}/claim`, adminToken, {})).status).toBe(200);
    });

    it('does not hand out a token for a CLI login approved before the account was disabled', async () => {
        const { developer, password } = await seedDeveloper();
        const admin = await seedDeveloper();
        const adminToken = await seedToken(admin.developer);
        const code = await (await api('POST', '/device/code', null, { client_name: 'x' })).json<{ device_code: string; user_code: string }>();
        const browser = new Browser();
        await browser.post('/device/login', { username: developer.username, password });
        await browser.post('/device/approve', { code: code.user_code, decision: 'approve' });
        expect((await api('POST', `/developers/${developer.username}/disable`, adminToken)).status).toBe(200);
        const response = await api('POST', '/device/token', null, { device_code: code.device_code });
        expect(response.status).toBe(400);
        expect((await response.json<{ error: string }>()).error).toBe('access_denied');
    });

    it('keeps the unknown-user dummy hash at the same cost as real hashes', async () => {
        const { DUMMY_PASSWORD_HASH, PASSWORD_ITERATIONS, SELF_SET_PASSWORD_ITERATIONS } = await import('../../src/worker/lib/crypto');
        const iterations = Number(DUMMY_PASSWORD_HASH.split('$')[1]);
        expect(iterations).toBe(PASSWORD_ITERATIONS);
        expect(iterations).toBe(SELF_SET_PASSWORD_ITERATIONS);
    });
});
