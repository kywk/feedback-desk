import { env, exports } from 'cloudflare:workers';
import { expect, it } from 'vitest';
import { app } from '../../src/worker/index';
import { addMessage, deleteReport, editMessage, findMessage, withdrawMessage } from '../../src/worker/lib/reports';
import { api, BASE, seedAttachment, seedDeveloper, seedProject, seedReport, seedToken, workerEnv } from './helpers';

it('has no dispatch routes or queue objects, even for authenticated and repeated requests', async () => {
    const { project } = await seedProject();
    const { report } = await seedReport(project);
    const token = await seedToken((await seedDeveloper()).developer);
    const machine = `/api/automation/${project.slug}/qa`;
    const team = `/projects/${project.slug}`;
    const review = `${team}/reports/${report.public_id}/automation/qa`;
    expect(app.routes.filter(({ path }) => path.includes('/automation'))).toEqual([]);
    expect((await env.DB.prepare("SELECT name FROM sqlite_schema WHERE name GLOB 'automation_*' OR sql LIKE '%automation_%'").all()).results).toEqual([]);

    const snapshot = async () => (await env.DB.prepare(`SELECT r.*, p.chat_version_owner, p.chat_version_client,
        (SELECT COUNT(*) FROM report_events WHERE report_id = r.id) AS events,
        (SELECT COUNT(*) FROM messages WHERE report_id = r.id) AS messages,
        (SELECT COUNT(*) FROM attachments WHERE report_id = r.id) AS files,
        (SELECT COUNT(*) FROM message_drafts WHERE report_id = r.id) AS drafts
        FROM reports r JOIN projects p ON p.id = r.project_id WHERE r.id = ?`).bind(report.id).first());
    const before = await snapshot();
    for (const auth of [token, token, null]) {
        for (const [method, paths] of [
            ['GET', ['events', 'inspection-links', 'retest-intents', 'retest-intents/1']],
            ['POST', ['input', 'claim', 'renew', 'progress', 'operations/intent', 'operations/receipt', 'decisions',
                'mr-links', 'local-branches', 'inspection-events', 'inspection-links', 'deployments', 'retest-runs', 'retest-results']],
        ] as const) {
            for (const path of paths) {
                const response = await exports.default.fetch(new Request(`${BASE}${machine}/${path}`, {
                    method, headers: auth ? { authorization: `Bearer ${auth}` } : {},
                }));
                expect(response.status, path).toBe(404);
            }
        }
        for (const path of [review, `${team}/automation/qa/deployments/1`, `${team}/automation/qa/retest-runs/1`]) {
            expect((await api('GET', path, auth)).status, path).toBe(auth ? 404 : 401);
        }
        for (const path of [`${review}/review`, `${review}/evidence`]) {
            expect((await api('POST', path, auth, {})).status, path).toBe(auth ? 404 : 401);
        }
    }
    expect(await snapshot()).toEqual(before);
});

it('keeps assignment and handoff separate from explicit manual control', async () => {
    const { project } = await seedProject();
    const { report } = await seedReport(project);
    const a = await seedToken((await seedDeveloper()).developer);
    const b = await seedToken((await seedDeveloper()).developer);
    const path = `/projects/${project.slug}/reports/${report.public_id}`;
    const source = () => env.DB.prepare('SELECT report_revision, manual_takeover FROM reports WHERE id = ?').bind(report.id).first();
    expect((await api('POST', path + '/claim', a, {})).status).toBe(200);
    expect((await api('POST', path + '/claim', b, {})).status).toBe(409);
    expect((await api('POST', path + '/claim', b, { force: true })).status).toBe(200);
    expect((await api('POST', path + '/handoff', b, { note: '已確認' })).status).toBe(201);
    expect(await source()).toEqual({ report_revision: 1, manual_takeover: 0 });
    await env.DB.prepare('UPDATE reports SET manual_takeover = 1 WHERE id = ?').bind(report.id).run();
    expect((await api('POST', path + '/release', b, {})).status).toBe(200);
    expect(await source()).toEqual({ report_revision: 2, manual_takeover: 1 });
});

it('revises effective input including attachment-only edits and preserves deletion identity', async () => {
    const { project } = await seedProject();
    const { report } = await seedReport(project);
    const revision = () => env.DB.prepare('SELECT report_revision FROM reports WHERE id = ?').bind(report.id).first<number>('report_revision');
    const update = (fields: string) => env.DB.prepare(`UPDATE reports SET ${fields} WHERE id = ?`).bind(report.id).run();
    await update('title = title, owner_last_read_at = CURRENT_TIMESTAMP');
    expect(await revision()).toBe(1);
    await update("title = '補充說明'");
    await update('shared_with_client = 1');
    expect(await revision()).toBe(3);
    const { id } = await addMessage(workerEnv, report, { author_type: 'reporter', author_name: null, body: '補件', uploads: [] });
    const message = (await findMessage(env.DB, report, id))!;
    expect(await revision()).toBe(4);
    const file = await seedAttachment(report, { messageId: id });
    expect(await revision()).toBe(5);
    await editMessage(workerEnv, report, message, { body: message.body, uploads: [], removeAttachmentIds: [file] });
    expect(await revision()).toBe(6);
    await editMessage(workerEnv, report, message, { body: '修正', uploads: [], removeAttachmentIds: [] });
    expect(await revision()).toBe(7);
    await withdrawMessage(env.DB, report, message);
    expect(await revision()).toBe(8);
    await update("status = 'completed', completed_at = CURRENT_TIMESTAMP");
    expect(await revision()).toBe(9);
    await deleteReport(workerEnv, report);
    expect(await env.DB.prepare('SELECT project_id, report_revision FROM report_deletions WHERE public_id = ?').bind(report.public_id).first())
        .toEqual({ project_id: project.id, report_revision: 10 });
});
