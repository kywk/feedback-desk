import { defineComponent, h, onBeforeUnmount, ref, shallowRef, type PropType } from 'vue'
import { list } from '../locale.ts'
import { common } from '../locales/common.ts'
import { copy } from '../locales/members.ts'
import { roles } from '../locales/members-editor.ts'
import { labels } from '../locales/organization.ts'
import { ApiError, id, readAll, type Schema } from './api.ts'
import { button, field, select } from './controls.ts'
import { summary } from './members-editor.ts'
import type { SetupContext } from './views.ts'

type Row = Schema['AccessMatrixRow']
type Space = Schema['WorkspaceSummary']
const width = 4

function validate(page: Schema['AccessMatrix'], org: string, columns: string[], group: string) {
  const users = new Set<string>()
  if (page.organizationId !== org || page.workspaceIds.length !== columns.length ||
      page.workspaceIds.some((v, i) => v !== columns[i])) throw new ApiError(503)
  for (const { member, groupIds, cells } of page.items) {
    const user = id(member.userId)
    if (!['human', 'service'].includes(member.kind) || users.has(user) || cells.length !== columns.length || group && !groupIds.includes(group) ||
        !['active', 'disabled'].includes(member.state) || !['member', 'organization_admin'].includes(member.role) ||
        new Set(groupIds.map(id)).size !== groupIds.length) throw new ApiError(503)
    users.add(user)
    cells.forEach((cell, i) => {
      if (member.state === 'disabled' && cell.state !== 'disabled' || cell.workspaceId !== columns[i] || typeof cell.canManage !== 'boolean' ||
          (cell.state === 'granted' ? !cell.roles.length || new Set(cell.roles).size !== cell.roles.length ||
            cell.roles.some(role => !Object.hasOwn(roles, role))
            : !['none', 'disabled'].includes(cell.state) || 'roles' in cell)) throw new ApiError(503)
    })
  }
}

export const AccessMatrix = defineComponent({
  props: {
    ctx: { type: Object as PropType<SetupContext>, required: true },
    manage: { type: Function as PropType<(user: string) => void>, required: true },
  },
  setup({ ctx, manage }) {
    const org = ctx.organization!.organizationId
    const send = ctx.orgRequest
    const lifetime = new AbortController()
    const signal = AbortSignal.any([ctx.signal, lifetime.signal])
    onBeforeUnmount(() => lifetime.abort())
    const spaces = shallowRef<Space[]>([]), groups = shallowRef(new Map<string, string>())
    const page = shallowRef<Schema['AccessMatrix']>()
    const selected = ref(''), search = ref(''), group = ref(''), space = ref('')
    const offset = ref(0), busy = ref(false), failed = ref(false)
    const history = ref<string[]>([])
    const columns = () => space.value ? spaces.value.filter(s => s.workspaceId === space.value)
      : spaces.value.slice(offset.value, offset.value + width)
    let applied = ''
    async function load(cursors: string[] = [], initialize = false) {
      if (busy.value || signal.aborted) return
      busy.value = true
      failed.value = false
      page.value = undefined
      selected.value = ''
      try {
        if (initialize) {
          const [rows, entries] = await Promise.all([
            readAll<Space>(send, '/workspaces', signal),
            readAll<Schema['OrganizationGroupSummary']>(send, '/groups', signal),
          ])
          signal.throwIfAborted()
          if (rows.some(s => s.organizationId !== org) || new Set(rows.map(s => id(s.workspaceId))).size !== rows.length)
            throw new ApiError(503)
          spaces.value = rows
          groups.value = new Map(entries.map(g => [id(g.groupId), g.name]))
        }
        const ids = columns().map(s => s.workspaceId)
        const params = new URLSearchParams({ limit: '25' })
        if (ids.length) params.set('workspaceIds', ids.join(','))
        if (group.value) params.set('groupId', id(group.value))
        if (applied) params.set('search', applied)
        if (cursors.length) params.set('cursor', cursors.at(-1)!)
        const { data } = await send<Schema['AccessMatrix']>('/access-matrix?' + params, { signal })
        signal.throwIfAborted()
        validate(data, org, ids, group.value)
        if (data.nextCursor && cursors.includes(data.nextCursor)) throw new ApiError(503)
        history.value = cursors
        page.value = data
      } catch {
        spaces.value = []
        groups.value = new Map()
        failed.value = true
      } finally { busy.value = false }
    }
    function filter(start = 0) {
      offset.value = start
      applied = search.value.trim()
      void load()
    }
    function person(row: Row) {
      const m = row.member
      return h('div', { class: 'stack', 'data-member': m.userId }, [
        h('strong', m.displayName), h('small', m.userId), summary(m),
        row.groupIds.length ? list(row.groupIds.map(g => groups.value.get(g) ?? g)) : null,
        m.kind === 'human' && button(copy.manage(m.displayName), () => manage(m.userId)),
      ])
    }
    function cell(row: Row, s: Space, i: number) {
      const c = row.cells[i], m = row.member
      return h('div', { class: 'stack' }, [
        c.state === 'granted' ? list(c.roles.map(r => roles[r])) : c.state === 'disabled' ? common.disabled : labels.noGrant,
        c.canManage && m.state === 'active' && s.state === 'active'
          ? button(labels.edit(m.displayName, s.name), () => ctx.editInWorkspace(s.workspaceId, m.userId))
          : h('small', labels.readonly),
      ])
    }
    const name = (s: Space) => s.name + ' · ' + s.slug
    function results(rows: Row[], cols: Space[]) {
      const row = rows.find(r => r.member.userId === selected.value)
      return [
        h('div', { class: 'access-table', tabindex: 0 }, h('table', [
          h('thead', h('tr', [h('th', { scope: 'col' }, labels.person),
            ...cols.map(s => h('th', { scope: 'col' }, name(s)))])),
          h('tbody', rows.map(r => h('tr', { key: r.member.userId }, [
            h('th', { scope: 'row' }, person(r)), ...cols.map((s, i) => h('td', cell(r, s, i))),
          ]))),
        ])),
        h('div', { class: 'access-person stack' }, [
          select(labels.person, selected.value, [{ value: '', label: labels.person },
            ...rows.map(({ member: m }) => ({ value: m.userId, label: m.displayName + ' · ' + m.userId }))],
          v => { selected.value = v }),
          row && person(row),
          row && cols.map((s, i) => h('section', { class: 'members-item' }, [h('strong', name(s)), cell(row, s, i)])),
        ]),
      ]
    }
    void load([], true)
    return () => {
      if (signal.aborted) return null
      if (failed.value) return h('div', { role: 'alert' }, [labels.failed, button(common.reload, () => {
        group.value = space.value = ''
        offset.value = 0
        void load([], true)
      })])
      const data = page.value, cols = columns()
      return h('section', { class: 'ds-panel stack access-panel' }, [
        h('h2', labels.matrix),
        h('fieldset', { class: 'row filters', disabled: busy.value }, [
          field(labels.search, search.value, v => { search.value = v }),
          button(common.search, () => filter()),
          select(labels.groups, group.value, [{ value: '', label: labels.allGroups },
            ...Array.from(groups.value, ([value, label]) => ({ value, label }))], v => { group.value = v; filter() }),
          select(common.workspace, space.value, [{ value: '', label: labels.allSpaces },
            ...spaces.value.map(s => ({ value: s.workspaceId, label: name(s) }))], v => { space.value = v; filter() }),
        ]),
        !space.value && spaces.value.length > width && h('div', { class: 'row' }, [
          button(labels.previous, () => filter(offset.value - width), false, busy.value || !offset.value),
          button(labels.next, () => filter(offset.value + width), false, busy.value || offset.value + width >= spaces.value.length),
          h('small', labels.outside),
        ]),
        !data ? h('p', { role: 'status' }, labels.unloaded + ' · ' + common.reading)
          : !data.items.length ? h('p', copy.noMatch) : results(data.items, cols),
        data && h('div', { class: 'row' }, [
          history.value.length > 0 && button(common.previousPage, () => void load(history.value.slice(0, -1))),
          data.nextCursor && button(common.nextPage, () => void load([...history.value, data.nextCursor!])),
        ]),
      ])
    }
  },
})
