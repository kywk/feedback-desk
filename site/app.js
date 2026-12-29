// Airedale Official Site Interactive Logic & Bilingual i18n
// Follows DESIGN.md 2.2.0 navigation/role model with English default and zh-TW switcher.

const LOCALE_KEY = 'airedale.site.locale';

const ICONS = {
  home: 'M3 10l9-7 9 7v11h-6v-7H9v7H3z',
  newReport: 'M12 4v16M4 12h16',
  myReports: 'M5 3h14v18H5zM9 8h6M9 12h6M9 16h4',
  myTodo: 'M4 12l5 5L20 6',
  allTickets: 'M4 5h16v14H4zM4 10h16M4 15h16',
  handoffs: 'M12 3L2 20h20zM12 9v4M12 16v1',
  aiTasks: 'M12 2l3 7 7 3-7 3-3 7-3-7-7-3 7-3z',
  reviews: 'M10 3a7 7 0 1 0 .01 0M15 15l6 6',
  runs: 'M12 3a9 9 0 1 0 .01 0M12 7v6l4 2',
  knowledge: 'M12 6L3 4v14l9 2 9-2V4zM12 6v14',
  settings: 'M12 3a9 9 0 1 0 .01 0M12 9a3 3 0 1 0 .01 0',
  system: 'M12 2l8 4v7l-8 9-8-9V6z',
  profile: 'M12 3a4 4 0 1 0 .01 0M4 21a8 8 0 0 1 16 0',
};

const ROLE_CONFIG = {
  en: {
    reporter: {
      badge: 'Reporter View',
      groups: [
        { title: '', items: [{ id: 'home', label: 'Home', icon: 'home', tab: 'panel-desk' }] },
        {
          title: 'Report Center',
          items: [
            { id: 'newReport', label: 'New Report', icon: 'newReport', tab: 'panel-intake' },
            { id: 'myReports', label: 'My Reports', icon: 'myReports', tab: 'panel-desk' },
          ],
        },
        { title: 'Settings', items: [{ id: 'profile', label: 'Profile', icon: 'profile', tab: 'panel-detail' }] },
      ],
    },
    developer: {
      badge: 'Engineer View',
      groups: [
        { title: '', items: [{ id: 'home', label: 'Home', icon: 'home', tab: 'panel-desk' }] },
        {
          title: 'Report Center',
          items: [
            { id: 'newReport', label: 'New Report', icon: 'newReport', tab: 'panel-intake' },
            { id: 'myReports', label: 'My Reports', icon: 'myReports', tab: 'panel-desk' },
          ],
        },
        {
          title: 'Workbench',
          items: [
            { id: 'allTickets', label: 'All Tickets', icon: 'allTickets', tab: 'panel-desk' },
            { id: 'myTodo', label: 'My To-Do', icon: 'myTodo', tab: 'panel-detail' },
            { id: 'handoffs', label: 'Needs Human', icon: 'handoffs', tab: 'panel-review' },
          ],
        },
        {
          title: 'AI Collaboration',
          items: [
            { id: 'aiTasks', label: 'AI Tasks', icon: 'aiTasks', tab: 'panel-monitor' },
            { id: 'reviews', label: 'Pending Review', icon: 'reviews', tab: 'panel-review' },
          ],
        },
        { title: 'Knowledge', items: [{ id: 'knowledge', label: 'Known Issues', icon: 'knowledge', tab: 'panel-detail' }] },
      ],
    },
    admin: {
      badge: 'Admin View',
      groups: [
        { title: '', items: [{ id: 'home', label: 'Home', icon: 'home', tab: 'panel-desk' }] },
        {
          title: 'Workbench',
          items: [{ id: 'allTickets', label: 'All Tickets', icon: 'allTickets', tab: 'panel-desk' }],
        },
        {
          title: 'AI Collaboration',
          items: [
            { id: 'reviews', label: 'Pending Review', icon: 'reviews', tab: 'panel-review' },
            { id: 'runs', label: 'Run History', icon: 'runs', tab: 'panel-monitor' },
          ],
        },
        {
          title: 'Settings',
          items: [
            { id: 'settings', label: 'Workspace Settings', icon: 'settings', tab: 'panel-monitor' },
            { id: 'system', label: 'System Admin', icon: 'system', tab: 'panel-intake' },
            { id: 'profile', label: 'Profile', icon: 'profile', tab: 'panel-detail' },
          ],
        },
      ],
    },
  },
  'zh-TW': {
    reporter: {
      badge: '報案人檢視',
      groups: [
        { title: '', items: [{ id: 'home', label: '首頁', icon: 'home', tab: 'panel-desk' }] },
        {
          title: '報案中心',
          items: [
            { id: 'newReport', label: '我要報案', icon: 'newReport', tab: 'panel-intake' },
            { id: 'myReports', label: '我的報案', icon: 'myReports', tab: 'panel-desk' },
          ],
        },
        { title: '設定', items: [{ id: 'profile', label: '個人設定', icon: 'profile', tab: 'panel-detail' }] },
      ],
    },
    developer: {
      badge: '工程師檢視',
      groups: [
        { title: '', items: [{ id: 'home', label: '首頁', icon: 'home', tab: 'panel-desk' }] },
        {
          title: '報案中心',
          items: [
            { id: 'newReport', label: '我要報案', icon: 'newReport', tab: 'panel-intake' },
            { id: 'myReports', label: '我的報案', icon: 'myReports', tab: 'panel-desk' },
          ],
        },
        {
          title: '處理工作台',
          items: [
            { id: 'allTickets', label: '全部工單', icon: 'allTickets', tab: 'panel-desk' },
            { id: 'myTodo', label: '我的待辦', icon: 'myTodo', tab: 'panel-detail' },
            { id: 'handoffs', label: '待人工介入', icon: 'handoffs', tab: 'panel-review' },
          ],
        },
        {
          title: 'AI 協作',
          items: [
            { id: 'aiTasks', label: 'AI 任務', icon: 'aiTasks', tab: 'panel-monitor' },
            { id: 'reviews', label: '待審查', icon: 'reviews', tab: 'panel-review' },
          ],
        },
        { title: '知識庫', items: [{ id: 'knowledge', label: '問題知識', icon: 'knowledge', tab: 'panel-detail' }] },
      ],
    },
    admin: {
      badge: '管理者檢視',
      groups: [
        { title: '', items: [{ id: 'home', label: '首頁', icon: 'home', tab: 'panel-desk' }] },
        {
          title: '處理工作台',
          items: [{ id: 'allTickets', label: '全部工單', icon: 'allTickets', tab: 'panel-desk' }],
        },
        {
          title: 'AI 協作',
          items: [
            { id: 'reviews', label: '待審查', icon: 'reviews', tab: 'panel-review' },
            { id: 'runs', label: '執行紀錄', icon: 'runs', tab: 'panel-monitor' },
          ],
        },
        {
          title: '設定',
          items: [
            { id: 'settings', label: '工作區設定', icon: 'settings', tab: 'panel-monitor' },
            { id: 'system', label: '系統管理', icon: 'system', tab: 'panel-intake' },
            { id: 'profile', label: '個人設定', icon: 'profile', tab: 'panel-detail' },
          ],
        },
      ],
    },
  },
};

const PANEL_TITLES = {
  en: {
    'panel-desk': 'All Tickets',
    'panel-detail': 'Ticket Detail | AD-1042',
    'panel-review': 'Pending Proposal Review',
    'panel-monitor': 'AI Tasks & Run History',
    'panel-intake': 'New Report',
  },
  'zh-TW': {
    'panel-desk': '全部工單',
    'panel-detail': '工單詳情｜AD-1042',
    'panel-review': '待審查方案',
    'panel-monitor': 'AI 任務與執行紀錄',
    'panel-intake': '我要報案',
  },
};

const DICT = {
  en: {
    'meta.title': 'Airedale — From Issue Report to Human-Verified Resolution',
    'meta.description':
      'Airedale brings built-in issue intake, Jira/GitLab tickets, AI triage, and human-verified decisions into one workspace—so everyone always knows who is waiting and what comes next.',
    'a11y.skip': 'Skip to main content',
    'nav.homeAria': 'Airedale Home',
    'nav.menuAria': 'Open navigation menu',
    'nav.menu': 'Menu',
    'nav.primaryAria': 'Primary navigation',
    'nav.coreValue': 'Core Value',
    'nav.workbench': 'Live UI',
    'nav.principles': 'Principles',
    'nav.architecture': 'Architecture',
    'nav.quickstart': 'Quick Start',
    'nav.localeAria': 'Language switcher',
    'nav.demo': 'Live Demo',
    'hero.eyebrow': '◷ Single Workspace · AI Triage · Human-Verified Decisions',
    'hero.title': 'From issue report to human-verified resolution',
    'hero.lead':
      'Airedale brings built-in issue reporting, Jira and GitLab tickets, AI triage, and human review into one calm workspace. Reporters always see who is handling their request and what is needed next, engineers trace every source and verification receipt, and manual workflows stay 100% usable even when AI is turned off.',
    'hero.ctaDemo': 'Launch 11-Screen Live Demo',
    'hero.ctaPreview': 'Explore UI Prototype',
    'hero.ctaQuickstart': 'Quick Start',
    'hero.factsAria': 'Key product highlights',
    'hero.fact1Label': 'Unified Intake',
    'hero.fact1Value': 'Built-in portal, Jira & GitLab in one queue',
    'hero.fact2Label': 'Clear Provenance',
    'hero.fact2Value': 'Original report, AI draft & human reply clearly separated',
    'hero.fact3Label': 'Human Control First',
    'hero.fact3Value': 'One-click human takeover; full manual fallback',
    'hero.notice':
      'Online Live Demo runs strictly in your browser with synthetic data—no backend servers, no real credentials, and no file uploads.',
    'hero.posterAria': 'Airedale brand illustration and lifecycle preview',
    'hero.imgAlt': 'Airedale terrier and issue resolution workflow illustration',
    'hero.stripAria': 'Core issue lifecycle',
    'hero.chip1': '◷ Submitted',
    'hero.chip2': '▷ AI Analyzing',
    'hero.chip3': '◎ Waiting for Human',
    'hero.chip4': '✓ Closed',
    'core.eyebrow': 'Core Value',
    'core.title': 'Why teams outgrow scattered tickets—and how Airedale fixes it',
    'core.desc':
      'When bug reports arrive across chat, email, Jira, and GitLab, both reporters and engineers lose track of who owns the next step. Airedale replaces guesswork with transparent handoffs and verifiable evidence.',
    'core.painBadge': "Today's Pain Points",
    'core.painTitle': 'Lost context, opaque waiting, and risky AI shortcuts',
    'core.pain1Title': 'Reporters are left in the dark',
    'core.pain1Desc':
      'After submitting a bug, users cannot tell whether anyone saw it, what information is missing, or how to reach a real engineer when automation stalls.',
    'core.pain2Title': 'Engineers juggle disconnected queues',
    'core.pain2Desc':
      'Internal reports, Jira issues, and GitLab tickets live in separate silos—forcing teams to copy-paste screenshots and rebuild reproduction context on every handoff.',
    'core.pain3Title': 'Unverified AI overwrites trust',
    'core.pain3Desc':
      'Generic bots alter original bug descriptions, silently ship stale drafts after a user updates a ticket, or claim a fix succeeded without receipts.',
    'core.solBadge': 'The Airedale Solution',
    'core.solTitle': 'One verified workspace where humans stay in command',
    'core.sol1Title': 'Clear ownership at every moment',
    'core.sol1Desc':
      'Every ticket explicitly shows who it is waiting on—Reporter, Engineer, Reviewer, or AI Worker—and lets reporters request human takeover in one click.',
    'core.sol2Title': 'Built-in intake alongside Jira & GitLab',
    'core.sol2Desc':
      'External trackers keep their source records while teams triage everything in one unified List or Kanban workbench without duplicating tickets.',
    'core.sol3Title': 'Evidence-backed AI with safe human gates',
    'core.sol3Desc':
      'Original reports are immutable, AI drafts are labeled separately from human replies, high-risk fixes require review reasons, and manual ops work even if AI is disabled.',
    'wb.eyebrow': 'UI / UX Preview · DESIGN 2.2.0',
    'wb.title': 'Experience the real shell, role views, and workflows',
    'wb.desc':
      "Built with Airedale's production tokens, dark teal-navy sidebar (248px / 68px collapsed), 64px top bar, and split detail layout. Switch roles below to see permissions adapt, or explore the five core views.",
    'wb.roleAria': 'Switch preview role',
    'wb.roleLabel': 'Preview role:',
    'wb.roleReporter': 'Reporter',
    'wb.roleDeveloper': 'Engineer',
    'wb.roleAdmin': 'Admin',
    'wb.railAria': 'Airedale sample sidebar navigation',
    'wb.orgName': 'Aurora Lab',
    'wb.spaceName': 'Workspace: Starport',
    'wb.toggleRailAria': 'Collapse or expand sidebar',
    'wb.crumbSpace': 'Starport',
    'wb.openFullDemo': 'Open Full Live Demo ↗',
    'wb.tabsAria': 'Airedale core views',
    'wb.tabDesk': 'Workbench',
    'wb.tabDetail': 'Detail & Thread',
    'wb.tabReview': 'AI Triage & Review',
    'wb.tabMonitor': 'Task Monitor',
    'wb.tabIntake': 'Direct Intake',
    'wb.filterSource': 'Source: All (Built-in / Jira / GitLab)',
    'wb.filterHint': '50 items/page · Filters preserved across List & Board',
    'wb.viewModeAria': 'Switch view mode',
    'wb.viewList': 'List',
    'wb.viewBoard': 'Board',
    'wb.unread': 'Unread',
    'wb.t1042Title': 'Checkout total does not recalculate after promo code',
    'wb.t1042Sub': 'Waiting on: Engineer (high-risk fix awaiting review)',
    'wb.t1042Status': '◎ Waiting for Human',
    'wb.t1042Meta': 'Built-in<br /><small>2026/12/29 02:18</small>',
    'wb.t1041Title': 'CSV export shifts columns on full-width parentheses',
    'wb.t1041Sub': 'Waiting on: AI triage & repository verification',
    'wb.t1041Status': '▷ Analyzing',
    'wb.t1041Meta': 'GitLab #814<br /><small>2026/12/29 01:45</small>',
    'wb.t1039Title': 'Switching org after SSO login keeps stale workspace roles',
    'wb.t1039Sub': 'Waiting on: Reporter info (timestamp & browser version)',
    'wb.t1039Status': '✎ Needs Info',
    'wb.t1039Meta': 'Jira CORE-219<br /><small>2026/12/28 23:10</small>',
    'wb.t1035Title': 'Warn before upload when batch attachment exceeds 32 MiB',
    'wb.t1035Sub': 'Waiting on: Reporter confirmation (deployed in v1.4.2)',
    'wb.t1035Status': '◎ Pending Acceptance',
    'wb.t1035Meta': 'Built-in<br /><small>2026/12/28 18:04</small>',
    'wb.colTodo': 'To Do',
    'wb.b1042': 'AD-1042 Promo total not updated',
    'wb.b1042Tag': 'High Risk · v4',
    'wb.b1042Meta': 'Built-in · 2026/12/29 02:18',
    'wb.colProgress': 'In Progress',
    'wb.b1041': 'AD-1041 CSV column shift',
    'wb.b1041Meta': 'GitLab #814 · 2026/12/29 01:45',
    'wb.colWait': 'Waiting Reply',
    'wb.b1039': 'AD-1039 SSO org role switch',
    'wb.b1039Meta': 'Jira CORE-219 · 2026/12/28 23:10',
    'wb.colDone': 'Done / Acceptance',
    'wb.b1035': 'AD-1035 32 MiB size warning',
    'wb.b1035Meta': 'Built-in · 2026/12/28 18:04',
    'wb.detailTitle': 'AD-1042 Checkout total does not recalculate after promo code',
    'wb.aiStopping': '◫ AI Stopping',
    'wb.waitBannerTitle': 'Currently waiting on: Engineer takeover confirmation',
    'wb.waitBannerDesc':
      'The reporter clicked "Request Human Help". Airedale blocks AI writes immediately and waits for a stop receipt before any automation can resume.',
    'wb.origLabel': 'Original Report (Immutable)',
    'wb.origBody':
      'After entering promo code VIP2026, the banner says "Applied", but the payable total stays at full price until I reload the page.',
    'wb.aiDraftLabel': 'Initial Verification & Reply Draft',
    'wb.aiConfirmedTag': 'AI Draft · Human Verified',
    'wb.aiDraftBody':
      'Checked <code>pricing-store.ts</code> in checkout-web: the async promo callback skips recalculating the summary. Reproduction test and patch suggestion are attached for engineer review.',
    'wb.teamNoteAria': 'Internal team note',
    'wb.teamNoteTitle': 'Internal Team Draft (Hidden from Reporter)',
    'wb.humanReplyTag': 'Human Reply',
    'wb.teamNoteBody':
      'This touches stacked promotion rules. Have a senior engineer verify billing edge cases before publishing the response.',
    'wb.asideTitle': 'Progress & Ownership',
    'wb.asideCtrlLabel': 'Human Control',
    'wb.asideCtrlVal': '◎ Waiting for Human (v4)',
    'wb.asideAiLabel': 'AI Task',
    'wb.asideAiVal': '◫ AI Stopping (awaiting receipt)',
    'wb.asideSrcLabel': 'Source System',
    'wb.asideSrcVal': 'Built-in Intake (Single Origin)',
    'wb.asideEtagLabel': 'Strong ETag',
    'wb.asideNotice':
      'On version mismatch (412), stale writes are blocked and the UI requires a fresh reload before any approval can apply.',
    'wb.revTitle': 'Proposal Review: checkout-web summary recalculation fix',
    'wb.revStatus': '◇ Pending Review',
    'wb.revHighRisk': 'High Risk: Quick-Approve Disabled',
    'wb.scoreAria': 'Five-axis analysis summary',
    'wb.sc1': 'Root Cause',
    'wb.sc2': 'Evidence',
    'wb.sc3': 'Test Coverage',
    'wb.sc4': 'Risk Scope',
    'wb.sc4Val': 'High (Billing)',
    'wb.sc5': 'Citations',
    'wb.sc5Val': '2 Verified Cases',
    'wb.repoBaseTitle': 'Repository & Base Commit',
    'wb.repoBaseBody':
      '<code>checkout-web @ main (9dc2c1c)</code> · Isolated runner may open an MR only; humans keep merge and deploy authority.',
    'wb.repoBaseGap': 'Missing evidence check: confirm multi-currency rounding tests are included.',
    'wb.gateTitle': 'Review Gate',
    'wb.gateDesc':
      'High-risk proposals require inspecting evidence, confirming input revision, and entering a review rationale.',
    'wb.gateCheck1': '✓ Latest input revision verified',
    'wb.gateCheck2': '✓ Records decision only; no auto-deploy',
    'wb.approveBtn': 'Approve Proposal',
    'wb.approveTitle': 'Requires evidence inspection and rationale in full app',
    'wb.rejectBtn': 'Simulate Send Back',
    'wb.rejectFeedback':
      'Simulated send-back: requested multi-currency rounding tests; prior approval state invalidated.',
    'wb.monTitle': 'Parallel AI Tasks & Reconciliation',
    'wb.monDesc':
      'Without dispatch, execution confirmation, or a stop receipt, Airedale shows Pending or Reconciling—never guessed completion.',
    'wb.mon1Title': 'AD-1041 · RD Repository Verification',
    'wb.mon1Sub': 'Lease active · Runner: Internal Agent · Model cost: $0.14',
    'wb.mon1Status': '▷ AI Analyzing',
    'wb.mon1Btn': 'Running',
    'wb.mon2Title': 'AD-1042 · PM Reply Draft',
    'wb.mon2Sub': 'Stop signal sent; awaiting stop receipt from worker',
    'wb.mon2Status': '◇ Reconciling',
    'wb.mon2Btn': 'Retry Blocked',
    'wb.mon2BtnTitle': 'Retry blocked while reconciling',
    'wb.mon3Title': 'AD-1038 · QA Evidence Check',
    'wb.mon3Sub': 'External runner did not report billing · Marked Cost Unknown (no fabricated estimate)',
    'wb.mon3Status': '✓ AI Complete',
    'wb.mon3Cost': 'Cost Unknown',
    'wb.inTitle': 'Submit Issue (Title & Description Only)',
    'wb.inFieldSummary': 'Summary',
    'wb.inValSummary': 'Checkout total does not recalculate after promo code',
    'wb.inFieldDesc': 'Description',
    'wb.inValDesc':
      'After applying VIP2026, the UI says Applied, yet the payable total stays unchanged until page reload.',
    'wb.inDropTitle': 'Attachments (Paste, Drag & Drop, or Pick · Max 32 MiB/file)',
    'wb.inDropFile': 'Attached: checkout-discount-bug.png (lazy thumbnails, Left/Right key preview)',
    'wb.inSafeTitle': 'Safety & Idempotency Guarantees',
    'wb.inSafe1': 'Resubmitting the same form reuses the idempotency key and returns the existing ticket ID.',
    'wb.inSafe2': 'Public intake shows the single-ticket lookup token once on receipt—never in URLs or logs.',
    'wb.inSafe3': '"Report Another" resets fields, attachments, and generates a fresh key automatically.',
    'wb.inSafe4': "Public portal exposes zero internal navigation or other teams' tickets.",
    'prin.eyebrow': 'Core UX Contract',
    'prin.title': 'Four non-negotiable user guarantees',
    'prin.desc':
      'Every Airedale screen prioritizes clarity of ownership, honest state reporting, and safe human control over decorative animations.',
    'prin.p1Title': 'Always see who is next',
    'prin.p1Desc':
      'Every view clearly states who the ticket is waiting on and what actions you can take right now—no guessing if AI is stuck.',
    'prin.p2Title': 'Provenance at a glance',
    'prin.p2Desc':
      'Original reports, AI-generated notes, human-verified AI drafts, internal team notes, and official replies are visually distinct and never mixed.',
    'prin.p3Title': 'Clear on revoke, block stale writes',
    'prin.p3Desc':
      '403/404 clears sensitive view state immediately; 412 blocks stale approvals and requests a reload; uncertain states reconcile before retry.',
    'prin.p4Title': 'Icons plus text, never color alone',
    'prin.p4Desc':
      'Every status uses a consistent icon and explicit text—no fake progress percentages—built for WCAG 2.2 AA and forced-colors mode.',
    'stat.eyebrow': 'Status Language & Quality Budget',
    'stat.title': 'Unified status vocabulary and frontend discipline',
    'stat.desc':
      'Web, CLI, and synthetic previews share identical status symbols and semantics, verified against strict bundle budgets and multi-engine responsive tests.',
    'stat.vocabTitle': 'Standard Statuses & Human-Control Priority',
    'stat.grpHuman': 'Human Control (Displayed First)',
    'stat.h1': '■ Blocked',
    'stat.h2': '◎ Waiting for Human',
    'stat.h3': '● Human Handling',
    'stat.h4': 'Ⅱ Awaiting Claim',
    'stat.grpProgress': 'Ticket Progress',
    'stat.p1': '◷ Submitted',
    'stat.p2': '▷ Analyzing',
    'stat.p3': '✎ Needs Info',
    'stat.p4': '◇ Pending Review',
    'stat.p5': '⚙ Fixing',
    'stat.p6': '◇ Verifying',
    'stat.p7': '◎ Pending Acceptance',
    'stat.p8': '✓ Closed',
    'stat.grpAi': 'AI Tasks & Content Provenance',
    'stat.a1': '◷ AI Queued',
    'stat.a2': '◫ AI Stopping',
    'stat.a3': '◇ Reconciling',
    'stat.a4': '⚠ AI Incomplete',
    'stat.a5': 'AI Generated',
    'stat.a6': 'AI Draft · Human Verified',
    'stat.a7': 'AI Assisted Edit',
    'stat.a8': 'Human Reply',
    'stat.budgetTitle': 'Accessibility, Breakpoints & Measured Budget',
    'stat.b1Label': 'Pre-login JS (gzip)',
    'stat.b1Budget': '/ budget 60 KB',
    'stat.b2Label': 'Stylesheet CSS (gzip)',
    'stat.b2Budget': '/ budget 5 KB',
    'stat.b3Label': 'Brand Artwork Assets',
    'stat.b3Budget': '/ budget 100 KB',
    'stat.b4Label': 'Accessibility Target',
    'stat.b4Detail': 'Focus moves to h1 on navigation; reduced-motion & high-contrast ready',
    'stat.b5Label': 'Responsive Matrix',
    'arch.eyebrow': 'Single-Site Architecture',
    'arch.title': 'Clear trust boundaries and module ownership',
    'arch.desc':
      'One Web app, CLI, versioned API, and primary database keep operations simple—while notifications, AI tools, and code runners stay isolated with least-privilege access.',
    'arch.flowAria': 'Airedale four-tier architecture',
    'arch.t1Tag': '1. Unified Entry',
    'arch.t1Title': 'Web · CLI · Intake MCP',
    'arch.t1Desc':
      'Shared OpenAPI 3.1 contract and authorization rules across password login, OIDC, guest single-ticket lookup, and app integrations.',
    'arch.t2Tag': '2. Standard Sources',
    'arch.t2Title': 'Built-in · Jira · GitLab',
    'arch.t2Desc':
      'External trackers retain source truth and closure authority. Optional DMZ webhook receiver persists first before internal pull.',
    'arch.t3Tag': '3. Core & Data',
    'arch.t3Title': 'Airedale API · PostgreSQL',
    'arch.t3Desc':
      'Single Flyway V1 schema, composite org/workspace foreign keys with RLS, strong ETag optimistic locking, and idempotent receipts.',
    'arch.t4Tag': '4. Isolated Runners',
    'arch.t4Title': 'Worker · Bridge · Runner',
    'arch.t4Desc':
      'PM, RD, Reviewer, and QA roles run within strict tool and budget limits—without main DB credentials or Docker socket mounts.',
    'qs.eyebrow': 'Quick Start',
    'qs.title': 'Try Airedale in minutes',
    'qs.desc':
      'Explore the 11-screen synthetic demo right in your browser with role switching (Reporter, Engineer, Admin), or build the workspace locally from the repository.',
    'qs.demoCardTitle': 'Option 1 · Browser Live Demo (No Backend Required)',
    'qs.demoCardDesc':
      'Pick a synthetic identity directly on the login screen (報案人 / 工程師 / 管理者) to test intake, triage, AI review, and human takeover.',
    'qs.demoCardBtn': 'Open Interactive Live Demo ↗',
    'qs.localCardTitle': 'Option 2 · Local Workspace Build & Docs',
    'qs.localCardLinks':
      'Full prerequisites and deployment guides live in the repository: <a href="https://github.com/kywk/feedback-desk/blob/main/README.md" target="_blank" rel="noopener noreferrer">README</a> · <a href="https://github.com/kywk/feedback-desk/blob/main/DESIGN.md" target="_blank" rel="noopener noreferrer">DESIGN.md</a> · <a href="https://github.com/kywk/feedback-desk/blob/main/docs/architecture/unified.md" target="_blank" rel="noopener noreferrer">Architecture Guide</a>',
    'qs.copyBtn': 'Copy',
    'qs.copied': 'Copied',
    'qs.copyFallback': 'Copy manually',
    'footer.demo': 'Live Demo',
    'footer.repo': 'GitHub Repository',
    'footer.design': 'Design Spec',
    'footer.specs': 'Product Specs',
    'footer.arch': 'Architecture Docs',
  },
  'zh-TW': {
    'meta.title': 'Airedale｜從報案到可驗證的處理結果',
    'meta.description':
      'Airedale 將內建報案、外部工單、AI 初判與人工審查整合在同一工作區。隨時看清現在等誰、能做什麼，並保留完整可驗證的人工流程。',
    'a11y.skip': '跳至主要內容',
    'nav.homeAria': 'Airedale 首頁',
    'nav.menuAria': '開啟導覽選單',
    'nav.menu': '選單',
    'nav.primaryAria': '主導覽',
    'nav.coreValue': '核心價值',
    'nav.workbench': '互動介面',
    'nav.principles': '設計原則',
    'nav.architecture': '系統架構',
    'nav.quickstart': '快速開始',
    'nav.localeAria': '語言切換',
    'nav.demo': '線上展示',
    'hero.eyebrow': '◷ 單一工作區・AI 初判・人工可驗證決策',
    'hero.title': '從報案到可驗證的處理結果',
    'hero.lead':
      'Airedale 將內建報案、Jira／GitLab 外部工單、AI 初判與人工審查整合在同一工作區。報案人隨時看清進度、補件或要求真人協助，工程師能追溯每次授權、證據與驗證收據；停用 AI 時，人工流程仍完整可用。',
    'hero.ctaDemo': '啟動 11 畫面線上展示',
    'hero.ctaPreview': '在頁面體驗介面原型',
    'hero.ctaQuickstart': '快速開始',
    'hero.factsAria': '核心產品重點',
    'hero.fact1Label': '統一收案入口',
    'hero.fact1Value': '內建報案、Jira 與 GitLab 集中同一佇列',
    'hero.fact2Label': '內容出處清晰',
    'hero.fact2Value': '報案原文、AI 草稿與人工回覆清楚區隔',
    'hero.fact3Label': '人工控制優先',
    'hero.fact3Value': '一鍵要求真人接手；停用 AI 仍完整可用',
    'hero.notice':
      '線上展示為純前端合成資料模擬，不連線任何後端服務、不使用真實憑證，也不會上傳任何檔案。',
    'hero.posterAria': 'Airedale 品牌視覺與流程狀態預覽',
    'hero.imgAlt': 'Airedale 梗犬與工單處理流程插畫',
    'hero.stripAria': '核心處理生命週期',
    'hero.chip1': '◷ 已受理',
    'hero.chip2': '▷ AI 分析中',
    'hero.chip3': '◎ 等待人工接手',
    'hero.chip4': '✓ 已結案',
    'core.eyebrow': '核心價值',
    'core.title': '為什麼分散的工單讓團隊失焦——以及 Airedale 如何解決',
    'core.desc':
      '當問題從聊天室、信箱、Jira 與 GitLab 四面八方湧入，報案人與工程師往往不知道現在究竟在等誰。Airedale 以清楚的交接節奏與可重驗的證據取代猜測。',
    'core.painBadge': '常見實務痛點',
    'core.painTitle': '脈絡遺失、等待不透明，以及令人不安的 AI 捷徑',
    'core.pain1Title': '報案人只能乾等，不知找誰',
    'core.pain1Desc':
      '送出問題後看不見目前等誰處理、缺少哪些資訊，自動化卡住時也找不到一鍵切換真人的明確出口。',
    'core.pain2Title': '工程師在多個工具間疲於奔命',
    'core.pain2Desc':
      '內建回報、Jira 任務與 GitLab Issue 各自孤立，每次轉手都得重新複製截圖與重現步驟。',
    'core.pain3Title': '缺乏護欄的 AI 破壞團隊信任',
    'core.pain3Desc':
      '一般機器人會改寫報案原文、在使用者補件後仍套用過期草稿，或在缺乏收據的情況下推定任務完成。',
    'core.solBadge': 'Airedale 解方',
    'core.solTitle': '單一可驗證工作區，讓決策權始終留在人手中',
    'core.sol1Title': '每一刻都看清在等誰',
    'core.sol1Desc':
      '每張工單固定顯示等待對象（報案人、工程師、審查人或 AI Worker），報案人隨時可一鍵要求真人接手。',
    'core.sol2Title': '內建報案與 Jira／GitLab 並肩運作',
    'core.sol2Desc':
      '外部系統保留原單與結案權，團隊則可在同一份清單或看板工作台集中處理，不必重複建單。',
    'core.sol3Title': '有證據的 AI 初判與人工審查閘門',
    'core.sol3Desc':
      '原文不可覆寫、AI 草稿與團隊筆記清楚標示，高風險方案強制填寫審查理由，停用 AI 時人工流程仍照常運作。',
    'wb.eyebrow': '介面互動預覽 · DESIGN 2.2.0',
    'wb.title': '同一套外殼、角色權限與互動節奏',
    'wb.desc':
      '以下直接採用 Airedale 正式前端的視覺變數、深色側欄（248px／68px 收合）、64px 頂列與雙欄詳情規範。試著切換角色觀察側欄權限變化，或點擊下方分頁。',
    'wb.roleAria': '切換預覽角色',
    'wb.roleLabel': '預覽身分：',
    'wb.roleReporter': '報案人',
    'wb.roleDeveloper': '工程師',
    'wb.roleAdmin': '管理者',
    'wb.railAria': 'Airedale 範例側欄導覽',
    'wb.orgName': '晨光實驗室',
    'wb.spaceName': '工作區：星港',
    'wb.toggleRailAria': '收合或展開側欄',
    'wb.crumbSpace': '星港',
    'wb.openFullDemo': '開啟完整展示 ↗',
    'wb.tabsAria': 'Airedale 核心畫面切換',
    'wb.tabDesk': '處理工作台',
    'wb.tabDetail': '詳情與對話',
    'wb.tabReview': 'AI 分析與審查',
    'wb.tabMonitor': '任務監控與對帳',
    'wb.tabIntake': '零門檻報案',
    'wb.filterSource': '來源：全部（內建／Jira／GitLab）',
    'wb.filterHint': '每頁 50 筆・篩選在清單與看板間保留',
    'wb.viewModeAria': '切換檢視模式',
    'wb.viewList': '清單',
    'wb.viewBoard': '看板',
    'wb.unread': '未讀',
    'wb.t1042Title': '結帳頁套用折扣碼後金額未即時重算',
    'wb.t1042Sub': '等待對象：工程師（高風險方案待審查）',
    'wb.t1042Status': '◎ 等待人工接手',
    'wb.t1042Meta': '內建報案<br /><small>2026/12/29 02:18</small>',
    'wb.t1041Title': '匯出報表含全形括號時 CSV 欄位錯位',
    'wb.t1041Sub': '等待對象：AI 初判與程式庫查證',
    'wb.t1041Status': '▷ 分析中',
    'wb.t1041Meta': 'GitLab #814<br /><small>2026/12/29 01:45</small>',
    'wb.t1039Title': 'SSO 登入後切換組織未更新工作區權限',
    'wb.t1039Sub': '等待對象：報案人補件（重現時間與瀏覽器版本）',
    'wb.t1039Status': '✎ 待補件',
    'wb.t1039Meta': 'Jira CORE-219<br /><small>2026/12/28 23:10</small>',
    'wb.t1035Title': '批次匯入附件超過 32 MiB 應於送出前提示',
    'wb.t1035Sub': '等待對象：報案人確認解決（已部署 v1.4.2）',
    'wb.t1035Status': '◎ 待驗收',
    'wb.t1035Meta': '內建報案<br /><small>2026/12/28 18:04</small>',
    'wb.colTodo': '待處理',
    'wb.b1042': 'AD-1042 結帳折扣碼未重算',
    'wb.b1042Tag': '高風險・v4',
    'wb.b1042Meta': '內建報案・2026/12/29 02:18',
    'wb.colProgress': '處理中',
    'wb.b1041': 'AD-1041 CSV 欄位錯位',
    'wb.b1041Meta': 'GitLab #814・2026/12/29 01:45',
    'wb.colWait': '等待回覆',
    'wb.b1039': 'AD-1039 SSO 切換組織權限',
    'wb.b1039Meta': 'Jira CORE-219・2026/12/28 23:10',
    'wb.colDone': '已完成／待驗收',
    'wb.b1035': 'AD-1035 附件上限提示',
    'wb.b1035Meta': '內建報案・2026/12/28 18:04',
    'wb.detailTitle': 'AD-1042 結帳頁套用折扣碼後金額未即時重算',
    'wb.aiStopping': '◫ AI 停止中',
    'wb.waitBannerTitle': '現在等待：工程師接手確認',
    'wb.waitBannerDesc':
      '報案人已點擊「要求真人協助」，系統先阻擋 AI 寫入並等待停止收據，確認後才可交回自動化。',
    'wb.origLabel': '報案原文（不可覆寫）',
    'wb.origBody':
      '輸入周年慶折扣碼 VIP2026 後，頁面顯示「套用成功」，但右下角應付總額仍維持原價，重新整理才更新。',
    'wb.aiDraftLabel': '初步查證與回覆草稿',
    'wb.aiConfirmedTag': 'AI 草擬・人工確認',
    'wb.aiDraftBody':
      '已比對 checkout-web 專案 <code>pricing-store.ts</code>，折扣計算未在非同步驗證回傳後觸發摘要重繪。已附上重現測試與建議補丁，請工程師審查後發布。',
    'wb.teamNoteAria': '團隊內部草稿',
    'wb.teamNoteTitle': '團隊內部草稿（報案人不可見）',
    'wb.humanReplyTag': '人工回覆',
    'wb.teamNoteBody':
      '此折扣邏輯涉及促銷疊加規則，先由資深工程師核對計費邊界，確認無副作用再發布公開回覆。',
    'wb.asideTitle': '進度與責任',
    'wb.asideCtrlLabel': '人工控制',
    'wb.asideCtrlVal': '◎ 等待人工接手（v4）',
    'wb.asideAiLabel': 'AI 任務',
    'wb.asideAiVal': '◫ AI 停止中（待收據）',
    'wb.asideSrcLabel': '來源系統',
    'wb.asideSrcVal': '內建報案（唯一原單）',
    'wb.asideEtagLabel': '強 ETag',
    'wb.asideNotice':
      '版本衝突（412）時會自動封鎖舊寫入並要求重讀，避免以過期核准覆寫新補件。',
    'wb.revTitle': '方案審查：checkout-web 折扣摘要重算修正',
    'wb.revStatus': '◇ 待審查',
    'wb.revHighRisk': '高風險：禁止快速核准',
    'wb.scoreAria': '五項分析評分',
    'wb.sc1': '問題定位',
    'wb.sc2': '證據完整度',
    'wb.sc3': '測試覆蓋',
    'wb.sc4': '風險邊界',
    'wb.sc4Val': '高（計費模組）',
    'wb.sc5': '知識引用',
    'wb.sc5Val': '2 筆已確認案例',
    'wb.repoBaseTitle': '程式庫與基底版本基準',
    'wb.repoBaseBody':
      '<code>checkout-web @ main (9dc2c1c)</code>・僅允許於隔離執行器建立 MR，人工保有合併與部署權。',
    'wb.repoBaseGap': '缺證檢查：需確認多幣別四捨五入測試是否包含在本次變更。',
    'wb.gateTitle': '審查閘門',
    'wb.gateDesc': '高風險方案須展開證據、核對輸入版本與政策，並填寫審查理由，不可一鍵略過。',
    'wb.gateCheck1': '✓ 已核對最新輸入版本',
    'wb.gateCheck2': '✓ 僅記錄決策，不自動部署',
    'wb.approveBtn': '核准方案',
    'wb.approveTitle': '須先於正式工作台展開證據並填寫理由',
    'wb.rejectBtn': '模擬退回補證',
    'wb.rejectFeedback': '已模擬退回方案：要求補充多幣別四捨五入測試，原核准狀態已失效。',
    'wb.monTitle': '平行 AI 任務與對帳狀態',
    'wb.monDesc': '沒有派工、執行確認或停止收據時，一律顯示待確認或待對帳，不推定完成。',
    'wb.mon1Title': 'AD-1041・RD 程式庫查證',
    'wb.mon1Sub': '租約有效・來源：內網代理・模型成本：$0.14',
    'wb.mon1Status': '▷ AI 分析中',
    'wb.mon1Btn': '執行中',
    'wb.mon2Title': 'AD-1042・PM 回覆草擬',
    'wb.mon2Sub': '已發送停止訊號，等待執行端回傳停止收據',
    'wb.mon2Status': '◇ 待對帳',
    'wb.mon2Btn': '禁止重試',
    'wb.mon2BtnTitle': '待對帳狀態禁止盲目重送',
    'wb.mon3Title': 'AD-1038・QA 驗證證據核對',
    'wb.mon3Sub': '外部實例未回報計費・標示成本未知（不估算虛構數字）',
    'wb.mon3Status': '✓ AI 分析完成',
    'wb.mon3Cost': '成本未知',
    'wb.inTitle': '我要報案（只需標題與問題描述）',
    'wb.inFieldSummary': '標題',
    'wb.inValSummary': '結帳頁套用折扣碼後金額未即時重算',
    'wb.inFieldDesc': '問題描述',
    'wb.inValDesc': '輸入周年慶折扣碼 VIP2026 後顯示套用成功，但應付總額未即時更新，重新整理後才顯示正確金額。',
    'wb.inDropTitle': '附件區（支援貼圖、拖放、選檔，單檔 32 MiB）',
    'wb.inDropFile': '已附檔：checkout-discount-bug.png（縮圖延遲載入，鍵盤左右鍵切換預覽）',
    'wb.inSafeTitle': '安全與冪等保障',
    'wb.inSafe1': '同一表單重送沿用冪等鍵，只取回原單號與原收據。',
    'wb.inSafe2': '公開報案僅於首次收據顯示限單憑證，絕不放進網址或日誌。',
    'wb.inSafe3': '「再報一單」自動清空欄位與附件並換發新金鑰。',
    'wb.inSafe4': '公開入口不含任何內部導覽或他案資訊。',
    'prin.eyebrow': '核心互動契約',
    'prin.title': '四大不可妥協的設計原則',
    'prin.desc': 'Airedale 的每個畫面都以「權限安全、狀態誠實、人工可控」為第一優先，而非炫技動畫。',
    'prin.p1Title': '隨時看清等誰與下一步',
    'prin.p1Desc': '任何時候都明確呈現「現在等誰、我能做什麼」，不讓報案人或工程師猜測 AI 是否卡住。',
    'prin.p2Title': '內容出處一眼可分',
    'prin.p2Desc': '報案原文、AI 產生、AI 草擬・人工確認、團隊內部草稿與正式人工回覆清楚區隔，原文絕不被覆蓋。',
    'prin.p3Title': '失權即清空、過期即封鎖',
    'prin.p3Desc': '403／404 立刻清空案件並聚焦說明；412 封鎖舊寫入要求重讀；結果不明先對帳，禁止盲目重送。',
    'prin.p4Title': '圖示加文字，不靠顏色',
    'prin.p4Desc': '狀態一律使用固定符號加明確中文詞彙，不使用虛構進度百分比，完整支援 WCAG 2.2 AA 與強制色彩模式。',
    'stat.eyebrow': '介面語言與品質預算',
    'stat.title': '統一狀態用語與前端效能紀律',
    'stat.desc': '全站 Web、CLI 與預覽共用一致的符號與語意，並以嚴格的壓縮體積與跨引擎響應式測試把關。',
    'stat.vocabTitle': '標準狀態與人工控制優先序',
    'stat.grpHuman': '人工控制（優先顯示）',
    'stat.h1': '■ 已封鎖',
    'stat.h2': '◎ 等待人工接手',
    'stat.h3': '● 人工處理中',
    'stat.h4': 'Ⅱ 等待人工接單',
    'stat.grpProgress': '案件進度',
    'stat.p1': '◷ 已受理',
    'stat.p2': '▷ 分析中',
    'stat.p3': '✎ 待補件',
    'stat.p4': '◇ 待審查',
    'stat.p5': '⚙ 修復中',
    'stat.p6': '◇ 驗證中',
    'stat.p7': '◎ 待驗收',
    'stat.p8': '✓ 已結案',
    'stat.grpAi': 'AI 任務與內容出處',
    'stat.a1': '◷ AI 排隊中',
    'stat.a2': '◫ AI 停止中',
    'stat.a3': '◇ 待對帳',
    'stat.a4': '⚠ AI 分析未完成',
    'stat.a5': 'AI 產生',
    'stat.a6': 'AI 草擬・人工確認',
    'stat.a7': 'AI 輔助編輯',
    'stat.a8': '人工回覆',
    'stat.budgetTitle': '無障礙、斷點與資源預算（實測）',
    'stat.b1Label': '登入前 JS（gzip）',
    'stat.b1Budget': '/ 預算 60 KB',
    'stat.b2Label': '樣式 CSS（gzip）',
    'stat.b2Budget': '/ 預算 5 KB',
    'stat.b3Label': '品牌圖片資源',
    'stat.b3Budget': '/ 預算 100 KB',
    'stat.b4Label': '無障礙目標',
    'stat.b4Detail': '換頁焦點移至 h1、支援減少動態與高對比',
    'stat.b5Label': '響應式回歸驗證',
    'arch.eyebrow': '單站整併架構',
    'arch.title': '明確的信任邊界與模組所有權',
    'arch.desc':
      '以單一 Web、CLI、版本化 API 與主要業務庫收斂營運複雜度；外部通知、模型工具與程式庫修復各自隔離，互不越權。',
    'arch.flowAria': 'Airedale 系統四層架構',
    'arch.t1Tag': '1. 統一入口層',
    'arch.t1Title': 'Web・CLI・報案 MCP',
    'arch.t1Desc': '同一組 OpenAPI 3.1 契約與權限規則。支援本機帳密、OIDC、公開限單查詢與其他應用直報。',
    'arch.t2Tag': '2. 標準來源介面',
    'arch.t2Title': '內建報案・Jira・GitLab',
    'arch.t2Desc': '外部系統保留原單與結案權。選配 DMZ Webhook Receiver 使用獨立專庫，由內網主動拉取並先落盤再 ACK。',
    'arch.t3Tag': '3. 核心與資料邊界',
    'arch.t3Title': 'Airedale API・PostgreSQL',
    'arch.t3Desc': '單一 Flyway V1、組織與工作區複合外鍵及 RLS、強 ETag 樂觀鎖、冪等收據與私有物件儲存。',
    'arch.t4Tag': '4. 隔離自動化執行',
    'arch.t4Title': 'Worker・Bridge・Runner',
    'arch.t4Desc': 'PM／RD／Reviewer／QA 分別受工具與預算限制。隔離修復執行器不掛載主庫、站台密鑰或 Docker socket。',
    'qs.eyebrow': '快速開始',
    'qs.title': '幾分鐘內體驗 Airedale',
    'qs.desc':
      '直接在瀏覽器啟動 11 畫面合成展示（支援報案人／工程師／管理者身分登入），或依專案文件在本機建置工作區。',
    'qs.demoCardTitle': '方式 1 · 瀏覽器線上展示（免後端）',
    'qs.demoCardDesc': '直接在登入頁選擇合成身分（報案人／工程師／管理者），體驗報案、初判、審查與真人接手。',
    'qs.demoCardBtn': '立即開啟線上展示 ↗',
    'qs.localCardTitle': '方式 2 · 本機建置與文件導覽',
    'qs.localCardLinks':
      '完整系統需求與部署設定請見儲存庫文件：<a href="https://github.com/kywk/feedback-desk/blob/main/README.md" target="_blank" rel="noopener noreferrer">README</a> · <a href="https://github.com/kywk/feedback-desk/blob/main/DESIGN.md" target="_blank" rel="noopener noreferrer">DESIGN.md</a> · <a href="https://github.com/kywk/feedback-desk/blob/main/docs/architecture/unified.md" target="_blank" rel="noopener noreferrer">架構文件</a>',
    'qs.copyBtn': '複製',
    'qs.copied': '已複製',
    'qs.copyFallback': '請手動複製',
    'footer.demo': '線上展示',
    'footer.repo': 'GitHub 儲存庫',
    'footer.design': '介面規範',
    'footer.specs': '重建規格',
    'footer.arch': '架構文件',
  },
};

let currentLocale = (() => {
  try {
    return localStorage.getItem(LOCALE_KEY) === 'zh-TW' ? 'zh-TW' : 'en';
  } catch {
    return 'en';
  }
})();

let currentRole = 'developer';
let currentPanelId = 'panel-desk';
let currentRailId = 'allTickets';
let renderWorkbench = () => {};

function t(key) {
  return DICT[currentLocale][key] ?? DICT.en[key] ?? key;
}

function applyLocale(locale, persist = true) {
  currentLocale = locale === 'zh-TW' ? 'zh-TW' : 'en';
  document.documentElement.lang = currentLocale === 'zh-TW' ? 'zh-Hant-TW' : 'en';
  document.title = t('meta.title');
  const metaDesc = document.querySelector('meta[name="description"]');
  if (metaDesc) metaDesc.setAttribute('content', t('meta.description'));

  if (persist) {
    try {
      localStorage.setItem(LOCALE_KEY, currentLocale);
    } catch {
      // Ignore storage failures
    }
  }

  for (const el of document.querySelectorAll('[data-i18n]')) {
    const val = DICT[currentLocale][el.dataset.i18n];
    if (val !== undefined) el.textContent = val;
  }

  for (const el of document.querySelectorAll('[data-i18n-html]')) {
    const val = DICT[currentLocale][el.dataset.i18nHtml];
    if (val !== undefined) el.innerHTML = val;
  }

  for (const el of document.querySelectorAll('[data-i18n-aria]')) {
    const val = DICT[currentLocale][el.dataset.i18nAria];
    if (val !== undefined) el.setAttribute('aria-label', val);
  }

  for (const el of document.querySelectorAll('[data-i18n-title]')) {
    const val = DICT[currentLocale][el.dataset.i18nTitle];
    if (val !== undefined) el.setAttribute('title', val);
  }

  for (const el of document.querySelectorAll('[data-i18n-alt]')) {
    const val = DICT[currentLocale][el.dataset.i18nAlt];
    if (val !== undefined) el.setAttribute('alt', val);
  }

  for (const el of document.querySelectorAll('[data-i18n-value]')) {
    const val = DICT[currentLocale][el.dataset.i18nValue];
    if (val !== undefined) el.value = val;
  }

  for (const btn of document.querySelectorAll('.locale-btn')) {
    const active = btn.dataset.locale === currentLocale;
    btn.setAttribute('aria-pressed', String(active));
  }

  renderWorkbench();
}

// 1. Responsive Topbar Navigation (<= 960px mobile drawer with Escape focus restore)
function initNavbar() {
  const navToggle = document.getElementById('nav-toggle');
  const navPanel = document.getElementById('site-nav-panel');
  if (!navToggle || !navPanel) return;

  const narrow = window.matchMedia('(max-width: 960px)');

  function syncNav() {
    const isNarrow = narrow.matches;
    navPanel.hidden = isNarrow;
    navToggle.setAttribute('aria-expanded', 'false');
  }

  syncNav();
  narrow.addEventListener('change', syncNav);

  navToggle.addEventListener('click', () => {
    const expanded = navToggle.getAttribute('aria-expanded') === 'true';
    navToggle.setAttribute('aria-expanded', String(!expanded));
    navPanel.hidden = expanded;
    if (!expanded) {
      navPanel.querySelector('a, button')?.focus();
    }
  });

  navPanel.addEventListener('click', (event) => {
    if (narrow.matches && event.target.closest('a')) {
      navPanel.hidden = true;
      navToggle.setAttribute('aria-expanded', 'false');
    }
  });

  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && narrow.matches && !navPanel.hidden) {
      navPanel.hidden = true;
      navToggle.setAttribute('aria-expanded', 'false');
      navToggle.focus();
    }
  });

  document.addEventListener('click', (event) => {
    if (
      narrow.matches &&
      !navPanel.hidden &&
      !navToggle.contains(event.target) &&
      !navPanel.contains(event.target)
    ) {
      navPanel.hidden = true;
      navToggle.setAttribute('aria-expanded', 'false');
    }
  });
}

// 2. Interactive Airedale App Frame (Role Switcher + Sidebar + Tabs + List/Board)
function initWorkbenchDemo() {
  const rail = document.getElementById('demo-rail');
  const railGroups = document.getElementById('demo-rail-groups');
  const toggleRailBtn = document.getElementById('toggle-rail-btn');
  const pageTitle = document.getElementById('demo-page-title');
  const roleBadge = document.getElementById('demo-role-badge');
  const roleButtons = Array.from(document.querySelectorAll('[data-role]'));
  const tabs = Array.from(document.querySelectorAll('.demo-tablist [role="tab"]'));
  const panels = Array.from(document.querySelectorAll('.demo-panel'));
  const rejectBtn = document.getElementById('demo-reject-btn');
  const reviewFeedback = document.getElementById('demo-review-feedback');
  let simulatedRejected = false;

  function createIconSvg(iconKey) {
    const d = ICONS[iconKey] || ICONS.home;
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    svg.setAttribute('width', '18');
    svg.setAttribute('height', '18');
    svg.setAttribute('viewBox', '0 0 24 24');
    svg.setAttribute('fill', 'none');
    svg.setAttribute('stroke', 'currentColor');
    svg.setAttribute('stroke-width', '1.7');
    svg.setAttribute('stroke-linecap', 'round');
    svg.setAttribute('stroke-linejoin', 'round');
    svg.setAttribute('aria-hidden', 'true');
    const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
    path.setAttribute('d', d);
    svg.appendChild(path);
    return svg;
  }

  function renderSidebar() {
    if (!railGroups) return;
    const cfg = ROLE_CONFIG[currentLocale][currentRole];
    railGroups.replaceChildren();
    if (roleBadge) roleBadge.textContent = cfg.badge;

    for (const group of cfg.groups) {
      if (group.title) {
        const heading = document.createElement('span');
        heading.className = 'rail-group-title';
        heading.textContent = group.title;
        railGroups.appendChild(heading);
      }
      for (const item of group.items) {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.title = item.label;
        btn.setAttribute('aria-label', item.label);
        if (item.id === currentRailId) {
          btn.setAttribute('aria-current', 'page');
        }
        btn.appendChild(createIconSvg(item.icon));
        const text = document.createElement('span');
        text.className = 'rail-item-text';
        text.textContent = item.label;
        btn.appendChild(text);
        btn.addEventListener('click', () => {
          currentRailId = item.id;
          selectPanel(item.tab, false);
          renderSidebar();
        });
        railGroups.appendChild(btn);
      }
    }
  }

  function selectPanel(panelId, focusTab = false) {
    currentPanelId = panelId;
    for (const tab of tabs) {
      const selected = tab.dataset.panel === panelId;
      tab.setAttribute('aria-selected', String(selected));
      tab.tabIndex = selected ? 0 : -1;
      if (selected && focusTab) tab.focus();
    }
    for (const panel of panels) {
      const active = panel.id === panelId;
      if (active) {
        panel.removeAttribute('hidden');
        panel.tabIndex = 0;
      } else {
        panel.setAttribute('hidden', 'until-found');
        panel.removeAttribute('tabindex');
      }
    }
    if (pageTitle) {
      pageTitle.textContent = PANEL_TITLES[currentLocale][panelId] || 'Airedale';
    }
  }

  renderWorkbench = () => {
    renderSidebar();
    selectPanel(currentPanelId, false);
    if (reviewFeedback) {
      reviewFeedback.textContent = simulatedRejected ? t('wb.rejectFeedback') : '';
    }
  };

  for (const tab of tabs) {
    tab.addEventListener('click', () => selectPanel(tab.dataset.panel));
    tab.addEventListener('keydown', (event) => {
      const index = tabs.indexOf(tab);
      let nextIndex = -1;
      if (event.key === 'ArrowRight') nextIndex = (index + 1) % tabs.length;
      else if (event.key === 'ArrowLeft') nextIndex = (index - 1 + tabs.length) % tabs.length;
      else if (event.key === 'Home') nextIndex = 0;
      else if (event.key === 'End') nextIndex = tabs.length - 1;
      if (nextIndex >= 0) {
        event.preventDefault();
        selectPanel(tabs[nextIndex].dataset.panel, true);
      }
    });
  }

  for (const panel of panels) {
    panel.addEventListener('beforematch', () => selectPanel(panel.id));
  }

  for (const btn of roleButtons) {
    btn.addEventListener('click', () => {
      currentRole = btn.dataset.role;
      for (const b of roleButtons) {
        b.setAttribute('aria-pressed', String(b === btn));
      }
      const roleGroups = ROLE_CONFIG[currentLocale][currentRole].groups;
      const firstGroup = roleGroups[1] || roleGroups[0];
      currentRailId = firstGroup.items[0].id;
      selectPanel(firstGroup.items[0].tab);
      renderSidebar();
    });
  }

  toggleRailBtn?.addEventListener('click', () => {
    const compact = rail?.classList.toggle('compact');
    toggleRailBtn.setAttribute('aria-expanded', String(!compact));
  });

  const listBtn = document.getElementById('view-list-btn');
  const boardBtn = document.getElementById('view-board-btn');
  const listView = document.getElementById('desk-list-view');
  const boardView = document.getElementById('desk-board-view');

  function setDeskMode(isBoard) {
    listBtn?.setAttribute('aria-pressed', String(!isBoard));
    boardBtn?.setAttribute('aria-pressed', String(isBoard));
    if (listView) listView.hidden = isBoard;
    if (boardView) boardView.hidden = !isBoard;
  }

  listBtn?.addEventListener('click', () => setDeskMode(false));
  boardBtn?.addEventListener('click', () => setDeskMode(true));

  for (const ticketBtn of document.querySelectorAll('[data-open-detail]')) {
    ticketBtn.addEventListener('click', () => {
      selectPanel('panel-detail');
    });
  }

  rejectBtn?.addEventListener('click', () => {
    simulatedRejected = true;
    if (reviewFeedback) {
      reviewFeedback.textContent = t('wb.rejectFeedback');
    }
  });
}

// 3. Language Switcher
function initLocaleSwitch() {
  for (const btn of document.querySelectorAll('.locale-btn')) {
    btn.addEventListener('click', () => {
      applyLocale(btn.dataset.locale, true);
    });
  }
}

// 4. Copy command buttons
function initCopyButtons() {
  for (const btn of document.querySelectorAll('.copy-btn')) {
    btn.addEventListener('click', async () => {
      const text = btn.dataset.copy;
      if (!text) return;
      try {
        await navigator.clipboard.writeText(text);
        btn.textContent = t('qs.copied');
      } catch {
        btn.textContent = t('qs.copyFallback');
      }
      setTimeout(() => {
        btn.textContent = t('qs.copyBtn');
      }, 1800);
    });
  }
}

initNavbar();
initWorkbenchDemo();
initLocaleSwitch();
initCopyButtons();
applyLocale(currentLocale, false);
