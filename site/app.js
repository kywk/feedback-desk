// Airedale Official Site Interactive Logic
// Follows DESIGN.md 2.1.0 navigation/role model and Modern Web Guidance patterns.

const ICONS = {
  首頁: 'M3 10l9-7 9 7v11h-6v-7H9v7H3z',
  我要報案: 'M12 4v16M4 12h16',
  我的報案: 'M5 3h14v18H5zM9 8h6M9 12h6M9 16h4',
  我的待辦: 'M4 12l5 5L20 6',
  全部工單: 'M4 5h16v14H4zM4 10h16M4 15h16',
  待人工介入: 'M12 3L2 20h20zM12 9v4M12 16v1',
  AI任務: 'M12 2l3 7 7 3-7 3-3 7-3-7-7-3 7-3z',
  待審查: 'M10 3a7 7 0 1 0 .01 0M15 15l6 6',
  執行紀錄: 'M12 3a9 9 0 1 0 .01 0M12 7v6l4 2',
  問題知識: 'M12 6L3 4v14l9 2 9-2V4zM12 6v14',
  工作區設定: 'M12 3a9 9 0 1 0 .01 0M12 9a3 3 0 1 0 .01 0',
  系統管理: 'M12 2l8 4v7l-8 9-8-9V6z',
  個人設定: 'M12 3a4 4 0 1 0 .01 0M4 21a8 8 0 0 1 16 0',
};

const ROLE_CONFIG = {
  reporter: {
    badge: '報案人檢視',
    groups: [
      { title: '', items: [{ label: '首頁', tab: 'panel-desk' }] },
      {
        title: '報案中心',
        items: [
          { label: '我要報案', tab: 'panel-intake' },
          { label: '我的報案', tab: 'panel-desk' },
        ],
      },
      { title: '設定', items: [{ label: '個人設定', tab: 'panel-detail' }] },
    ],
  },
  developer: {
    badge: '工程師檢視',
    groups: [
      { title: '', items: [{ label: '首頁', tab: 'panel-desk' }] },
      {
        title: '報案中心',
        items: [
          { label: '我要報案', tab: 'panel-intake' },
          { label: '我的報案', tab: 'panel-desk' },
        ],
      },
      {
        title: '處理工作台',
        items: [
          { label: '全部工單', tab: 'panel-desk' },
          { label: '我的待辦', tab: 'panel-detail' },
          { label: '待人工介入', tab: 'panel-review' },
        ],
      },
      {
        title: 'AI 協作',
        items: [
          { label: 'AI 任務', tab: 'panel-monitor' },
          { label: '待審查', tab: 'panel-review' },
        ],
      },
      { title: '知識庫', items: [{ label: '問題知識', tab: 'panel-detail' }] },
    ],
  },
  admin: {
    badge: '管理者檢視',
    groups: [
      { title: '', items: [{ label: '首頁', tab: 'panel-desk' }] },
      {
        title: '處理工作台',
        items: [{ label: '全部工單', tab: 'panel-desk' }],
      },
      {
        title: 'AI 協作',
        items: [
          { label: '待審查', tab: 'panel-review' },
          { label: '執行紀錄', tab: 'panel-monitor' },
        ],
      },
      {
        title: '設定',
        items: [
          { label: '工作區設定', tab: 'panel-monitor' },
          { label: '系統管理', tab: 'panel-intake' },
          { label: '個人設定', tab: 'panel-detail' },
        ],
      },
    ],
  },
};

const PANEL_TITLES = {
  'panel-desk': '全部工單',
  'panel-detail': '工單詳情｜AD-1042',
  'panel-review': '待審查方案',
  'panel-monitor': 'AI 任務與執行紀錄',
  'panel-intake': '我要報案',
};

// 1. Responsive Popover Navbar (Modern Web Guidance)
function initNavbar() {
  const header = document.getElementById('site-header');
  const inner = header?.querySelector('.header-inner');
  const menu = document.getElementById('site-menu');
  if (!header || !inner || !menu) return;

  let lastWidth = 0;

  function syncLayout() {
    const isWideNow = header.classList.contains('is-wide');
    const currentWidth = header.clientWidth;
    if (!isWideNow && currentWidth <= lastWidth && lastWidth > 0) return;
    lastWidth = currentWidth;

    const wasOpen = !isWideNow && menu.matches(':popover-open');
    header.classList.add('is-measuring');
    header.classList.add('is-wide');
    menu.removeAttribute('popover');

    const fits = inner.scrollWidth <= inner.clientWidth + 1;

    if (!fits) {
      header.classList.remove('is-wide');
      menu.setAttribute('popover', 'auto');
      if (wasOpen && typeof menu.showPopover === 'function') {
        try {
          menu.showPopover();
        } catch {
          // Ignore if already open or unsupported
        }
      }
    }

    requestAnimationFrame(() => header.classList.remove('is-measuring'));
  }

  // Close mobile popover when clicking a hash link
  menu.addEventListener('click', (event) => {
    const link = event.target.closest('a[href^="#"]');
    if (link && menu.hasAttribute('popover') && typeof menu.hidePopover === 'function') {
      menu.hidePopover();
    }
  });

  if (typeof ResizeObserver !== 'undefined') {
    const observer = new ResizeObserver(syncLayout);
    observer.observe(header);
    observer.observe(menu);
  } else {
    window.addEventListener('resize', syncLayout);
  }
  syncLayout();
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

  let currentRole = 'developer';
  let currentPanelId = 'panel-desk';
  let currentRailLabel = '全部工單';

  function createIconSvg(label) {
    const d = ICONS[label.replaceAll(' ', '')] || ICONS.首頁;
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
    const cfg = ROLE_CONFIG[currentRole];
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
        if (item.label === currentRailLabel) {
          btn.setAttribute('aria-current', 'page');
        }
        btn.appendChild(createIconSvg(item.label));
        const text = document.createElement('span');
        text.className = 'rail-item-text';
        text.textContent = item.label;
        btn.appendChild(text);
        btn.addEventListener('click', () => {
          currentRailLabel = item.label;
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
      pageTitle.textContent = PANEL_TITLES[panelId] || 'Airedale';
    }
  }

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

  // Sync hidden="until-found" matches from browser Find-in-Page
  for (const panel of panels) {
    panel.addEventListener('beforematch', () => selectPanel(panel.id));
  }

  // Role switcher
  for (const btn of roleButtons) {
    btn.addEventListener('click', () => {
      currentRole = btn.dataset.role;
      for (const b of roleButtons) {
        b.setAttribute('aria-pressed', String(b === btn));
      }
      const firstGroup = ROLE_CONFIG[currentRole].groups[1] || ROLE_CONFIG[currentRole].groups[0];
      currentRailLabel = firstGroup.items[0].label;
      selectPanel(firstGroup.items[0].tab);
      renderSidebar();
    });
  }

  // Sidebar compact toggle
  toggleRailBtn?.addEventListener('click', () => {
    const compact = rail?.classList.toggle('compact');
    toggleRailBtn.setAttribute('aria-expanded', String(!compact));
  });

  // List / Kanban segmented view toggle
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

  // Clicking a ticket opens the Detail panel
  for (const ticketBtn of document.querySelectorAll('[data-open-detail]')) {
    ticketBtn.addEventListener('click', () => {
      selectPanel('panel-detail');
    });
  }

  // Review feedback button
  const rejectBtn = document.getElementById('demo-reject-btn');
  const reviewFeedback = document.getElementById('demo-review-feedback');
  rejectBtn?.addEventListener('click', () => {
    if (reviewFeedback) {
      reviewFeedback.textContent = '已模擬退回方案：要求補充多幣別四捨五入測試，原核准狀態已失效。';
    }
  });

  renderSidebar();
  selectPanel(currentPanelId);
}

// 3. Copy command buttons
function initCopyButtons() {
  for (const btn of document.querySelectorAll('.copy-btn')) {
    btn.addEventListener('click', async () => {
      const text = btn.dataset.copy;
      if (!text) return;
      const original = btn.textContent;
      try {
        await navigator.clipboard.writeText(text);
        btn.textContent = '已複製';
      } catch {
        btn.textContent = '請手動複製';
      }
      setTimeout(() => {
        btn.textContent = original;
      }, 1800);
    });
  }
}

initNavbar();
initWorkbenchDemo();
initCopyButtons();
