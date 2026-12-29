const LOCALE_KEY = 'airedale.site.locale';

const DICT = {
  en: {
    'meta.title': 'Airedale — Ticket ownership and next steps',
    'meta.description': 'Airedale lists portal, Jira and GitLab tickets in one queue, each with its status and next step.',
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
    'hero.title': 'See who handles each ticket next',
    'hero.lead': 'When reports arrive through the portal, Jira and GitLab, support teams can miss open tickets during shift changes. Airedale shows each ticket’s status in one queue so agents can decide whether to ask for details or bring in an engineer.',
    'hero.ctaDemo': 'Live Demo',
    'hero.ctaQuickstart': 'Quick Start',
    'hero.imgAlt': 'Airedale terrier and ticket workflow',
    'core.title': 'AD-106 · Members can’t open a shared folder',
    'core.label1': 'Reported issue',
    'core.step1': 'The reporter tried opening the folder on two devices. Signing out and back in didn’t help.',
    'core.label2': 'AI analysis',
    'core.step2': 'AI suggests group permissions may be out of sync. Without the incident time and authorization records, the cause remains unclear.',
    'core.label3': 'Next step',
    'core.step3': 'Changing group permissions could affect every member. The engineer can review the evidence and send the proposal back for revision.',
    'wb.title': 'Workbench preview',
    'wb.openFullDemo': 'Full Demo ↗',
    'wb.note': 'Select Human review and expand “R3 高風險方案” to see who could be affected. The preview is in Traditional Chinese. Switching tabs resets the synthetic data.',
    'wb.desk': 'Tickets',
    'wb.detail': 'Conversation',
    'wb.review': 'Human review',
    'wb.monitor': 'Task monitor',
    'wb.intake': 'New report',
    'prin.title': 'Human review and AI drafts',
    'prin.desc': 'The original report stays separate from AI drafts and team notes. Engineers can take over and work with AI turned off.',
    'stat.title': 'Ticket and AI status',
    'stat.desc': 'A ticket can show “Waiting for Human” while the AI task still says “Stopping”. New AI writes are blocked while Airedale waits for confirmation.',
    'arch.title': 'Architecture and source permissions',
    'arch.desc': 'The web app and CLI share one API. Airedale checks workspace and source permissions for each action. Jira and GitLab retain control over closing their tickets.',
    'qs.title': 'Quick Start',
    'qs.demoCardTitle': 'Try it in your browser',
    'qs.demoCardDesc': 'Choose a role on the Traditional Chinese login screen. The demo uses synthetic data and needs no account.',
    'qs.demoCardBtn': 'Live Demo ↗',
    'qs.localCardTitle': 'Build locally',
    'qs.docs': 'Prerequisites (README)',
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
    'meta.title': 'Airedale｜工單負責人與下一步',
    'meta.description': 'Airedale 把內建報案、Jira 和 GitLab 工單放在同一份清單，列出每張工單的進度與下一步。',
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
    'hero.title': '一眼看懂工單等誰接手',
    'hero.lead': '報案分散在內建表單、Jira 和 GitLab，客服交班時容易漏看工單。Airedale 集中顯示各張工單的進度，方便客服判斷該請報案人補件，還是交給工程師。',
    'hero.ctaDemo': '線上展示',
    'hero.ctaQuickstart': '快速開始',
    'hero.imgAlt': 'Airedale 梗犬與工單處理流程',
    'core.title': 'AD-106 · 成員無法開啟共用資料夾',
    'core.label1': '報案內容',
    'core.step1': '報案人在兩台裝置上都遇到相同問題，重新登入後仍然打不開共用資料夾。',
    'core.label2': 'AI 初判',
    'core.step2': '群組權限可能尚未同步，但缺少問題發生時間和授權紀錄，還無法確認原因。',
    'core.label3': '下一步',
    'core.step3': '調整群組授權可能影響所有成員。工程師可以先核對證據，必要時退回方案，請團隊修訂。',
    'wb.title': '工作台預覽',
    'wb.openFullDemo': '完整展示 ↗',
    'wb.note': '選擇「人工審查」，展開「R3 高風險方案」查看可能影響哪些成員。預覽使用繁中，切換分頁會重置合成資料。',
    'wb.desk': '工單清單',
    'wb.detail': '工單對話',
    'wb.review': '人工審查',
    'wb.monitor': '任務監控',
    'wb.intake': '新增報案',
    'prin.title': '人工審查與 AI 草稿',
    'prin.desc': '報案原文、AI 草稿與團隊筆記分開顯示。工程師可接手，停用 AI 後仍可全程人工處理。',
    'stat.title': '工單與 AI 狀態',
    'stat.desc': '工單顯示「等待人工接手」時，任務可能仍在「AI 停止中」。等待停止確認期間，系統已封鎖 AI 寫入。',
    'arch.title': '系統架構與來源權限',
    'arch.desc': 'Web 與 CLI 共用一套 API。每次操作都會檢查工作區與原單權限，Jira 和 GitLab 工單仍由原系統決定結案。',
    'qs.title': '快速開始',
    'qs.demoCardTitle': '瀏覽器體驗',
    'qs.demoCardDesc': '在登入頁選擇合成身分即可體驗範例工單，免註冊。',
    'qs.demoCardBtn': '線上展示 ↗',
    'qs.localCardTitle': '本機建置',
    'qs.docs': '環境需求（README）',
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

  for (const btn of document.querySelectorAll('.locale-btn')) {
    const active = btn.dataset.locale === currentLocale;
    btn.setAttribute('aria-pressed', String(active));
  }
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

function initWorkbenchDemo() {
  const tabs = [...document.querySelectorAll('.feature-tabs [role="tab"]')];
  const panel = document.getElementById('demo-panel');
  const frame = panel.querySelector('iframe');

  function select(tab) {
    for (const item of tabs) {
      item.tabIndex = item === tab ? 0 : -1;
      item.setAttribute('aria-selected', String(item === tab));
    }
    panel.setAttribute('aria-labelledby', tab.id);
    tab.focus({ preventScroll: true });
    tab.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    frame.contentWindow.showFeature?.(tab.id);
  }

  tabs.forEach((tab, index) => {
    tab.addEventListener('click', () => select(tab));
    tab.addEventListener('keydown', (event) => {
      const destinations = {
        ArrowRight: (index + 1) % tabs.length,
        ArrowLeft: (index + tabs.length - 1) % tabs.length,
        Home: 0,
        End: tabs.length - 1,
      };
      if (!Object.hasOwn(destinations, event.key)) return;
      event.preventDefault();
      select(tabs[destinations[event.key]]);
    });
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

function revealDetail() {
  const target = document.getElementById(location.hash.slice(1));
  const detail = target?.closest('details');
  if (detail) detail.open = true;
}

window.addEventListener('hashchange', revealDetail);
document.querySelectorAll('.site-header a[href^="#"]').forEach((link) => {
  link.addEventListener('click', () => {
    if (link.hash === location.hash) revealDetail();
  });
});
revealDetail();
initNavbar();
initWorkbenchDemo();
initLocaleSwitch();
initCopyButtons();
applyLocale(currentLocale, false);
