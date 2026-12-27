/** 在工程内临时实例上操作真实 qB 文件选择，不拦截任何 API 响应。 */
import { test, expect, devices } from '@playwright/test';
import { appendFile, mkdir, mkdtemp, readFile, rmdir, unlink, writeFile } from 'node:fs/promises';
import { basename, join } from 'node:path';

test.beforeEach(async ({ request }) => {
  const fixture = await request.get('/_fixture');
  expect(fixture.ok()).toBeTruthy();
  expect(await fixture.text()).toBe(process.env.NB_TEST_HASH);
});

test('站点工具栏在宽屏和窄屏均能完整显示，搜索可清空', async ({ page }) => {
  await page.goto('/media');
  const search = page.getByPlaceholder('搜索标题、分类或站点');
  await expect(page.getByRole('heading', { name: '站点', exact: true })).toHaveCount(1);
  await page.getByRole('button', { name: '获取最新' }).click();
  await expect(page.getByText('请先在站点设置中配置 Cookie')).toBeVisible();
  for (const width of [1440, 830, 375]) {
    await page.setViewportSize({ width, height: 800 });
    await expect(search).toBeInViewport();
    await expect(page.getByRole('button', { name: '同步 qB' })).toBeInViewport();
    await expect(page.getByRole('switch', { name: '置顶优先' })).toBeInViewport();
    const toolbar = page.getByRole('search', { name: '站点搜索与筛选' });
    expect(await toolbar.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  }
  await expect(page.locator('.media-item')).toHaveCount(1);
  await search.fill('no-matching-local-torrent');
  await expect(page.locator('.media-item')).toHaveCount(0);
  await search.clear();
  await expect(page.locator('.media-item')).toHaveCount(1);
});

test('站点页 qB 进度筛选在刷新后保留，切换或重置时清除旧条件', async ({ page }) => {
  await page.goto('/media');
  const menu = page.getByRole('menu', { name: 'qB 状态筛选' });
  const trigger = page.getByRole('button', { name: /^qB\s*(全部|已完成|已添加|未添加)$/ });
  await trigger.click();
  await menu.getByText('已完成', { exact: true }).click();
  await expect(page).toHaveURL(
    ({ searchParams }) => searchParams.get('qb_task') === 'present' && searchParams.get('qb_progress') === 'complete',
  );
  await page.reload();
  await expect(trigger).toContainText('已完成');
  await trigger.click();
  await menu.getByText('未完成', { exact: true }).click();
  await expect(page).toHaveURL(/\/media\?qb_task=present$/);
  await menu.getByText('未添加', { exact: true }).click();
  await expect(page).toHaveURL(/\/media\?qb_task=absent$/);
  await menu.getByRole('button', { name: '重置筛选' }).click();
  await expect(page).toHaveURL(/\/media$/);
  await expect(trigger).toContainText('全部');
});

test('手机站点页不横向溢出，双列选择在刷新和切换屏宽后保留', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 800 });
  await page.goto('/media');
  const card = page.locator('.media-item').first();
  const settings = page.getByRole('button', { name: '打开媒体快捷设置' });
  await expect(card).toBeVisible();
  const singleWidth = await card.evaluate((el) => el.clientWidth);
  await settings.click();
  await page.getByRole('button', { name: '小卡片 · 双列' }).click();
  await expect.poll(() => card.evaluate((el) => el.clientWidth)).toBeLessThanOrEqual(singleWidth / 2);
  await page.reload();
  await expect(card).toBeVisible();
  await expect(page.locator('.media-pagination input').first()).toBeVisible();
  expect(await page.locator('.media-view').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  expect(await card.evaluate((el) => el.clientWidth)).toBeLessThanOrEqual(singleWidth / 2);
  await page.setViewportSize({ width: 1280, height: 800 });
  await settings.click();
  await expect(page.getByText(/卡片最小宽度/)).toBeVisible();
  await page.setViewportSize({ width: 320, height: 800 });
  await page.getByRole('button', { name: '大卡片 · 单列' }).click();
  await expect.poll(() => card.evaluate((el) => el.clientWidth)).toBe(singleWidth);
});

test('同排卡片撑高时标题和标签仍紧跟封面', async ({ page }) => {
  await page.goto('/media');
  const card = page.locator('.media-layout-card .media-item').first();
  await expect(card.locator('.media-title-row')).toBeVisible();
  const positions = () =>
    card.evaluate((item) =>
      ['.media-title-row', '.media-tags', '.media-metrics'].map(
        (selector) => item.querySelector(selector)!.getBoundingClientRect().top - item.getBoundingClientRect().top,
      ),
    );
  const before = await positions();
  // 模拟同排另一张卡片展开 qB 状态后增加的行高。
  await card.evaluate((item) => (item.style.minHeight = `${item.offsetHeight + 240}px`));
  expect(await positions()).toEqual(before);
});

test('文件页收藏跨刷新保留，可从快捷栏与目录选择器直达并取消', async ({ page, request }) => {
  const parent = process.env.NB_TEST_MANAGED_DIR!;
  const path = join(parent, 'Browser only');
  await page.goto('/files?path=' + encodeURIComponent(parent));
  const bar = page.getByRole('navigation', { name: '收藏目录' });
  const edit = page.getByRole('button', { name: '编辑路径' });
  await expect(page.getByTestId('file-entry-Browser only')).toBeVisible();
  await expect(bar).toHaveCount(0);
  await edit.click();
  const input = page.getByRole('textbox', { name: '目录路径' });
  await expect(input).toBeFocused();
  await input.fill(path);
  await input.press('Escape');
  await expect(input).toHaveCount(0);
  await edit.click();
  await expect(input).toHaveValue(parent);
  await input.fill(path);
  await input.press('Enter');
  const video = page.getByTestId('file-entry-sample video.mp4');
  await expect(video).toBeVisible();
  await expect(video.getByRole('link', { name: '播放' })).not.toHaveAttribute('disabled');
  await page.getByRole('button', { name: '收藏当前目录', exact: true }).click();
  const shortcut = bar.getByRole('button', { name: 'Browser only' });
  await expect(shortcut).toHaveAttribute('title', path);
  await page.reload();
  await expect(shortcut).toHaveAttribute('aria-current', 'location');
  await bar.getByRole('button', { name: '管理收藏目录' }).click();
  await page.getByRole('textbox', { name: '目录别名' }).fill('视频示例');
  await page.getByRole('button', { name: '保存', exact: true }).click();
  const renamed = bar.getByRole('button', { name: '视频示例' });
  await expect(renamed).toBeVisible();
  await page.getByRole('navigation', { name: '目录路径' }).getByTitle(parent, { exact: true }).click();
  const folder = page.getByTestId('file-entry-Browser only');
  await expect(folder).toBeVisible();
  await renamed.click();
  await expect(video).toBeVisible();
  await page.getByTestId('file-back').click();
  await expect(folder).toBeVisible();
  await folder.getByRole('button', { name: /目录包含/ }).click();
  await page.getByRole('button', { name: '移动任务目录' }).click();
  const pickerRequest = page.waitForRequest('**/api/files/browse');
  await page.getByRole('button', { name: '浏览目录', exact: true }).click();
  expect((await pickerRequest).postDataJSON().include_qb).toBe(false);
  const picker = page.getByRole('dialog').filter({ hasText: '选择目标保存目录' });
  await picker.getByRole('button', { name: '视频示例' }).click();
  await expect(picker.getByText('sample video.mp4', { exact: true })).toBeVisible();
  await picker.getByRole('button', { name: '取消' }).click();
  await expect(picker).toBeHidden();
  const editor = page.getByRole('dialog').filter({ hasText: '当前保存目录' });
  await editor.getByRole('button', { name: '取消', exact: true }).click();
  await expect(editor).toBeHidden();
  await page.getByRole('dialog').filter({ hasText: '关联 qB 任务' }).getByRole('button', { name: 'close' }).click();
  await page.getByTestId('file-forward').click();
  await expect(video).toBeVisible();
  await page.getByRole('button', { name: '取消收藏当前目录' }).click();
  await expect(bar).toHaveCount(0);
  expect(await (await request.get('/api/files/favorites')).json()).toEqual({ items: [] });
});

test('文件页按名称和归属组合筛选，排序保持目录优先，刷新补齐 qB', async ({ page }) => {
  const path = process.env.NB_TEST_MANAGED_DIR!;
  const name = 'Browser unlinked.txt';
  await writeFile(join(path, name), 'local file', { flag: 'wx' });
  try {
    const initial = page.waitForRequest('**/api/files/browse');
    await page.goto('/files?path=' + encodeURIComponent(path));
    expect((await initial).postDataJSON()).toEqual({ path, qb_mode: 'cached' });
    const linked = page.getByTestId('file-entry-Browser only');
    const unlinked = page.getByTestId('file-entry-' + name);
    await expect(linked.getByText(/目录包含/)).toBeVisible();
    await expect(unlinked.getByText('未关联')).toBeVisible();
    const search = page.getByPlaceholder('筛选当前目录...');
    await search.fill('BROWSER ONLY');
    await expect(linked).toBeVisible();
    await expect(unlinked).toHaveCount(0);
    await expect(page.getByText(/显示 1 \/ \d+ 项/)).toBeVisible();
    const filters = page.getByLabel('归属筛选');
    await filters.getByText('未关联', { exact: true }).click();
    await expect(page.getByText('没有符合条件的条目')).toBeVisible();
    await search.fill('browser');
    await expect(unlinked).toBeVisible();
    await expect(linked).toHaveCount(0);
    await filters.getByText('已关联', { exact: true }).click();
    await expect(unlinked).toHaveCount(0);
    await expect(linked).toBeVisible();
    await filters.getByText('全部', { exact: true }).click();
    const rows = page.getByTestId(/^file-entry-Browser /);
    await expect(rows.first()).toHaveAttribute('data-testid', 'file-entry-Browser collection');
    await page.getByRole('button', { name: '名称，升序' }).click();
    await expect(rows.first()).toHaveAttribute('data-testid', 'file-entry-Browser only');
    await expect(rows.last()).toHaveAttribute('data-testid', 'file-entry-' + name);
    // 仅延迟同步请求，所有响应均来自真实后端。
    let resume!: () => void;
    const gate = new Promise<void>((resolve) => (resume = resolve));
    await page.route('**/api/files/browse', async (route) => {
      if (route.request().postDataJSON().qb_mode === 'sync') await gate;
      await route.continue();
    });
    const cached = page.waitForRequest('**/api/files/browse');
    const sync = page.waitForRequest(
      (r) => r.url().endsWith('/api/files/browse') && r.postDataJSON().qb_mode === 'sync',
    );
    await page.getByRole('button', { name: '刷新', exact: true }).click();
    expect((await cached).postDataJSON()).toEqual({ path, qb_mode: 'cached', refresh_qb: true });
    expect((await sync).postDataJSON()).toEqual({ path, qb_mode: 'sync' });
    const badge = linked.getByRole('button', { name: /目录包含/ });
    try {
      await expect(badge).toBeDisabled();
      await badge.dispatchEvent('click');
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await linked.click({ button: 'right' });
      await expect(page.getByText('打开目录', { exact: true })).toBeVisible();
      await expect(page.getByText('管理 qB 任务', { exact: true })).toHaveCount(0);
      await page.keyboard.press('Escape');
      await expect(page.getByText('打开目录', { exact: true })).toBeHidden();
    } finally {
      resume();
    }
    await expect(badge).toBeEnabled();
    await expect(unlinked.getByText('未关联')).toBeVisible();
    await page.setViewportSize({ width: 320, height: 800 });
    await expect(page.getByRole('navigation', { name: '目录路径' }).getByTitle(path, { exact: true })).toBeInViewport({
      ratio: 0.95,
    });
    await expect(page.getByRole('button', { name: '文件工具' })).toBeInViewport();
    expect(await page.locator('.file-manager-page').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  } finally {
    await unlink(join(path, name));
  }
});

test('文件页多任务可在弹窗内滚到底部，说明支持悬停与键盘', async ({ page }) => {
  const path = process.env.NB_TEST_MANAGED_DIR!;
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/files?path=' + encodeURIComponent(path));
  await expect(page.getByTestId('file-entry-Browser only')).toBeVisible();
  await page.getByRole('button', { name: '上一级', exact: true }).click();
  await page
    .getByTestId('file-entry-' + basename(path))
    .getByRole('button', { name: /目录包含 .*个任务/ })
    .click();
  const tasks = page.getByRole('dialog').filter({ hasText: '关联 qB 任务' });
  const hint = tasks.getByRole('button', { name: '任务关联与操作范围说明' });
  const text = page.getByText(/移动和删除会影响整个任务/);
  await hint.hover();
  await expect(text).toBeInViewport();
  await hint.click();
  await page.mouse.move(0, 0);
  await expect(text).toBeInViewport();
  await hint.press('Escape');
  await expect(text).toBeHidden();
  await hint.press('Enter');
  await expect(text).toBeInViewport();
  await hint.press('Escape');
  const list = tasks.locator('.task-list');
  await expect(list).toBeInViewport({ ratio: 1 });
  expect(await list.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
  const last = list.getByRole('button', { name: '设置分类并移动' }).last();
  await last.scrollIntoViewIfNeeded();
  await expect(last).toBeInViewport({ ratio: 1 });
  expect(await list.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
});

test('文件页从扫描进入单项恢复，取消后直接打开时清除旧候选', async ({ page }) => {
  await page.goto('/files?path=' + encodeURIComponent(process.env.NB_TEST_RECOVERY_DIR!));
  const entry = page.getByTestId('file-entry-Local browser');
  await expect(entry.getByText('未关联')).toBeVisible();
  await expect(page.getByText(/Torrent 大小索引/)).toHaveCount(0);
  await page.getByRole('button', { name: '扫描丢失任务' }).click();
  await expect(page.getByRole('dialog').getByText(/Torrent 大小索引 1\/1/)).toBeVisible();
  await expect(page.getByTestId('recover-scan-batch')).toHaveText('自动恢复 1 项');
  await page.getByRole('button', { name: /Local browser.*matched/ }).click();
  const confirm = page.getByTestId('confirm-recovery');
  await expect(confirm).toBeEnabled();
  await expect(page.getByText(/test-site\/1 · 3 文件/)).toBeVisible();
  await page.getByRole('button', { name: '取消' }).click();
  await expect(confirm).toBeHidden();

  const more = entry.getByRole('button', { name: '更多操作' });
  await more.press('Enter');
  const recover = page.getByText('尝试恢复 qB 任务', { exact: true });
  await expect(recover).toBeVisible();
  expect((await recover.boundingBox())!.x).toBeGreaterThan((await more.boundingBox())!.x - 300);
  await recover.click();
  await page.getByText('仅站点网页', { exact: true }).click();
  await page.getByTestId('preview-recovery').click();
  await expect(page.getByRole('dialog').getByText(/Test Site.*no cookies/i)).toBeVisible();
  await expect(confirm).toBeDisabled();
  await page.getByText('仅本地数据库', { exact: true }).click();
  await page.getByTestId('preview-recovery').click();
  await expect(confirm).toBeEnabled();
  await page.getByText('直接 torrent URL', { exact: true }).click();
  await expect(confirm).toBeDisabled();
  await expect(page.getByText(/可恢复候选|test-site\/1 · 3 文件/)).toHaveCount(0);
  await page.getByText('仅本地数据库', { exact: true }).click();
  await expect(confirm).toBeDisabled();
  await page.getByRole('button', { name: '取消' }).click();
  await expect(entry.getByText('未关联')).toBeVisible();
});

test('文件页补填失败时禁用未关联筛选与恢复', async ({ page }) => {
  const root = await mkdtemp(join(process.env.NB_TEST_ROOT!, 'browse-'));
  const path = join(root, 'clip.txt');
  await writeFile(path, 'fixture');
  await page.goto('/files?path=' + encodeURIComponent(root));
  const entry = page.getByTestId('file-entry-clip.txt');
  await expect(entry.getByText('未关联')).toBeVisible();
  await page.route('**/api/files/browse', async (route) => {
    if (route.request().postDataJSON().qb_mode === 'sync') {
      await unlink(path);
      await rmdir(root);
    }
    await route.continue();
  });
  await page.getByRole('button', { name: '刷新', exact: true }).click();
  await expect(page.getByText(/暂时无法更新 qB 归属/)).toBeVisible();
  await expect(entry.getByText('关联未知')).toBeVisible();
  await expect(entry.getByRole('button', { name: '更多操作' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: '扫描丢失任务' })).toBeDisabled();
  await expect(page.getByLabel('归属筛选').locator('input[value="unlinked"]')).toBeDisabled();
});

test('文件页预览期间改选的分类优先于自动推断', async ({ page, request }) => {
  const root = process.env.NB_TEST_RECOVERY_DIR!;
  expect(
    (await request.post('/api/qb/categories', { data: { name: 'PreviewChoice', save_path: root } })).ok(),
  ).toBeTruthy();
  await page.goto('/files?path=' + encodeURIComponent(root));
  const entry = page.getByTestId('file-entry-Local browser');
  await expect(entry.getByText('未关联')).toBeVisible();
  await entry.getByRole('button', { name: '更多操作' }).click();
  await page.getByText('尝试恢复 qB 任务', { exact: true }).click();
  let resume!: () => void;
  const gate = new Promise<void>((resolve) => (resume = resolve));
  await page.route('**/api/qb/recovery/preview', async (route) => {
    await gate;
    await route.continue();
  });
  const preview = page.waitForResponse('**/api/qb/recovery/preview');
  await page.getByTestId('preview-recovery').click();
  const category = page.getByRole('dialog').locator('.n-select').last();
  try {
    await category.click();
    await page.getByText('自动判断 / qB 默认分类', { exact: true }).click();
  } finally {
    resume();
  }
  expect((await (await preview).json()).category).toBe('PreviewChoice');
  await expect(page.getByTestId('confirm-recovery')).toBeEnabled();
  await expect(category).toContainText('自动判断 / qB 默认分类');
});

test('批量恢复绑定哈希，人工处置完成前锁定扫描', async ({ page, request }) => {
  const root = await mkdtemp(join(process.env.NB_TEST_ROOT!, 'batch-'));
  const target = join(root, 'Local browser');
  await mkdir(join(target, 'video'), { recursive: true });
  // 大小与本地样本相同，内容不同，真实 qB 校验应失败并保留暂停任务。
  await writeFile(join(target, 'intro.mp4'), Buffer.alloc(32768));
  await writeFile(join(target, 'video', 'main.mp4'), Buffer.alloc(65536));
  await writeFile(join(target, 'video', 'caption.srt'), Buffer.alloc(1024));
  await page.goto('/files?path=' + encodeURIComponent(root));
  await page.getByRole('button', { name: '扫描丢失任务' }).click();
  const batch = page.waitForRequest('**/api/qb/recovery/batch');
  const refresh = page.waitForRequest('**/api/files/browse');
  await page.getByTestId('recover-scan-batch').click();
  expect((await batch).postDataJSON().items[0].expected_info_hash).toBe(process.env.NB_TEST_HASH);
  expect((await refresh).postDataJSON()).toEqual({ path: root, qb_mode: 'cached' });
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('needs_attention')).toBeVisible();
  let resume!: () => void;
  const gate = new Promise<void>((resolve) => (resume = resolve));
  await page.route('**/api/qb/recovery/*/action', async (route) => {
    await gate;
    await route.continue();
  });
  const rescan = dialog.getByRole('button', { name: '重新扫描' });
  try {
    await dialog.getByRole('button', { name: '删除任务', exact: true }).click();
    await expect(rescan).toBeDisabled();
    await expect(dialog.getByRole('switch')).toBeDisabled();
    await page.keyboard.press('Escape');
    await expect(dialog).toBeVisible();
  } finally {
    resume();
  }
  await expect(dialog.getByText(/已删除 qB 任务/)).toBeVisible();
  await expect(rescan).toBeEnabled();
  await expect
    .poll(async () => (await request.get('/api/qb/torrents/' + process.env.NB_TEST_HASH + '/files')).status())
    .toBe(400);
});

test('文件页取消移动可返回任务，提交后显示可关闭的浮动反馈', async ({ page }) => {
  await page.goto('/files?path=' + encodeURIComponent(process.env.NB_TEST_MANAGED_DIR!));
  const entry = page.getByTestId('file-entry-Browser only');
  await expect(entry.getByText(/目录包含/)).toBeVisible();
  await entry.getByRole('button', { name: '更多操作' }).click();
  await page.getByText('管理 qB 任务', { exact: true }).click();
  await expect(page.getByText('Hash：' + process.env.NB_TEST_VIDEO_HASH)).toBeVisible();
  await page.getByRole('button', { name: '移动任务目录' }).click();
  const path = page.getByPlaceholder('qB 保存目录的绝对路径');
  await expect(path).toBeVisible();
  await expect(path).not.toHaveValue('');
  await page.getByRole('button', { name: '取消' }).click();
  await expect(path).toBeHidden();
  await expect(page.getByRole('button', { name: '设置分类并移动' })).toBeVisible();

  // 原样提交隔离实例的当前目录，不改变后续视频用例的文件路径。
  await page.getByRole('button', { name: '移动任务目录' }).click();
  const refresh = page.waitForRequest('**/api/files/browse');
  await page.getByRole('button', { name: '提交移动' }).click();
  expect((await refresh).postDataJSON()).toEqual({ path: process.env.NB_TEST_MANAGED_DIR, qb_mode: 'cached' });
  const notice = page.locator('.n-message').filter({ hasText: '已提交给 qB' });
  await expect(notice).toBeInViewport();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await notice.getByRole('button', { name: 'close' }).click();
  await expect(page.getByText(/已提交给 qB/)).toHaveCount(0);
});

test('任务被移除后，重开清除删除错误，分类创建和应用结果在编辑框内同时可见', async ({ page, request }) => {
  const hash = process.env.NB_TEST_FEEDBACK_HASH!;
  await page.goto('/files?path=' + encodeURIComponent(process.env.NB_TEST_MANAGED_DIR!));
  const tasks = page.getByRole('dialog').filter({ hasText: '关联 qB 任务' });
  async function openTasks() {
    await expect(page.getByTestId('file-entry-Browser feedback').getByText(/目录包含/)).toBeVisible();
    await page.getByTestId('file-entry-Browser feedback').getByRole('button', { name: '更多操作' }).click();
    await page.getByText('管理 qB 任务', { exact: true }).click();
    await expect(tasks.getByText('Hash：' + hash)).toBeVisible();
  }
  await openTasks();
  // 保持弹窗里的旧快照，由另一个请求仅移除这份测试任务。
  const endpoint = '/api/qb/torrents/' + hash;
  expect((await request.delete(endpoint, { data: { delete_files: false } })).ok()).toBeTruthy();
  await expect.poll(async () => (await request.get(endpoint + '/files')).status()).toBe(400);
  await tasks.getByRole('button', { name: '选择删除方式' }).click();
  await page.getByText('仅删除任务，保留文件', { exact: true }).click();
  const missing = /qBittorrent torrent not found/;
  await expect(tasks.getByText(missing)).toBeVisible();
  await tasks.getByRole('button', { name: 'close' }).click();
  await expect(tasks).toBeHidden();
  await openTasks();
  await expect.soft(tasks.getByText(missing)).toHaveCount(0);

  await tasks.getByRole('button', { name: '设置分类并移动' }).click();
  const editor = page.getByRole('dialog').filter({ hasText: '当前保存目录' });
  await editor.getByText('新建分类', { exact: true }).click();
  await editor.getByPlaceholder('分类名称，例如 影视/动画').fill('Feedback');
  await editor.getByRole('button', { name: '创建分类并应用' }).click();
  await expect(editor.getByText(missing)).toBeVisible();
  await expect(editor.getByText(/分类已创建/)).toBeVisible();
  await editor.getByRole('button', { name: '取消' }).click();
  await expect(page.getByText(/分类已创建/)).toHaveCount(0);
  await tasks.getByRole('button', { name: '设置分类并移动' }).click();
  await expect(editor).toBeVisible();
  await expect(editor.getByText(/分类已创建|qBittorrent torrent not found/)).toHaveCount(0);
  // 在编辑器打开期间触发后台补填，已消失的任务不能继续提交。
  await page.getByRole('button', { name: '刷新', exact: true, includeHidden: true }).dispatchEvent('click');
  await expect(editor).toBeHidden();
  await expect(tasks).toBeHidden();
  await expect(page.getByTestId('file-entry-Browser feedback').getByText('未关联')).toBeVisible();
});

test('预览和管理下载文件，返回站点页时立即请求 qB 状态', async ({ page }) => {
  await page.goto('/media');
  await page.getByRole('button', { name: '下载 Local browser', exact: true }).click();
  await expect(page.getByText('已选择下载 3 / 3', { exact: false })).toBeVisible();
  await expect(page.locator('.download-modal strong').filter({ hasText: 'Local browser' })).toBeVisible();
  await expect(page.locator('.download-modal textarea')).toHaveCount(0);
  await page.getByRole('button', { name: '仅视频', exact: true }).click();
  await page.getByRole('checkbox', { name: 'intro.mp4', exact: true }).click();
  await expect(page.getByText('已选择下载 1 / 3', { exact: false })).toBeVisible();
  await page.getByText('添加后保持暂停', { exact: true }).click();
  await page.getByRole('button', { name: '发送到 qBittorrent' }).click();
  await expect(page.getByRole('button', { name: '恢复 Local browser' })).toBeVisible({ timeout: 15000 });
  const details = page.locator('.media-metrics').getByRole('button');
  const remove = page.getByRole('button', { name: '选择删除方式' });
  await expect(remove).toBeHidden();
  await details.hover();
  await expect(page.getByText(/^评论 /)).toBeVisible();
  await expect(remove).toBeHidden();
  await details.click();
  await expect(remove).toBeVisible();
  await details.press('Enter');
  await expect(remove).toBeHidden();
  await expect(page.getByText(/^评论 /)).toBeHidden();
  await page.getByRole('button', { name: '管理文件' }).click();
  const intro = page.getByRole('checkbox', { name: /intro\.mp4$/ });
  const main = page.getByRole('checkbox', { name: /main\.mp4$/ });
  await expect(main).toBeChecked();
  await expect(intro).not.toBeChecked();
  await page.getByText('删除本地文件', { exact: true }).click();
  await expect(main).not.toBeChecked();
  await expect(main).toBeDisabled();
  await page.getByText('下载选择', { exact: true }).click();
  await expect(main).toBeChecked();
  await page.getByRole('checkbox', { name: /caption\.srt$/ }).click();
  await page.getByRole('button', { name: /应用下载选择/ }).click();
  await expect(page.getByText(/下载选择已保存/)).toBeVisible();
  await page.getByRole('button', { name: '关闭', exact: true }).last().click();
  await page.getByRole('navigation').getByRole('link', { name: '媒体库', exact: true }).click();
  await expect(page).toHaveURL(/\/libraries$/);
  const immediate = page.waitForResponse((response) => response.url().endsWith('/api/qb/poll?rid=0') && response.ok(), {
    timeout: 5000,
  });
  await page.getByRole('link', { name: '站点', exact: true }).first().click();
  const poll = await (await immediate).json();
  expect(poll.connected).toBe(true);
  expect(
    poll.updates.some((u: { qb_status: { hash: string } }) => u.qb_status.hash === process.env.NB_TEST_HASH),
  ).toBeTruthy();
});

test('媒体库按修改时间排序并在刷新后保留偏好', async ({ page }) => {
  await page.goto('/libraries/' + process.env.NB_TEST_LIBRARY);
  const names = page.locator('.library-entry-copy strong');
  await expect(names).toHaveCount(2);
  await page.getByText('默认顺序', { exact: true }).click();
  await page.getByText('修改时间 · 最新优先', { exact: true }).click();
  await expect(names).toHaveText(['part 2.mp4', 'part 10.mp4']);
  await page.locator('.library-tools').getByText('修改时间 · 最新优先', { exact: true }).click();
  await page.getByText('修改时间 · 最早优先', { exact: true }).click();
  await expect(names).toHaveText(['part 10.mp4', 'part 2.mp4']);
  await page.reload();
  await expect(names).toHaveText(['part 10.mp4', 'part 2.mp4']);
  await page.getByPlaceholder('搜索名称或相对路径').fill('part 2');
  await expect(names).toHaveText(['part 2.mp4']);
});

test('Mihomo 实例预览、接管、订阅维护与异常反馈', async ({ page }) => {
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const controller = process.env.NB_TEST_MIHOMO!;
  expect(controller).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
  await page.goto('/settings/mihomo');
  await button('新建实例').click();
  const host = page.getByPlaceholder(/主机:控制端口/);
  await host.fill('127.0.0.1:7890');
  await button('测试连接').click();
  await expect(page.getByText(/7890 是代理端口/)).toBeVisible();
  await host.clear();
  await button('保存实例').click();
  await expect(button('打开面板')).toBeDisabled();
  await button('初始化配置').click();
  await page.getByText('自定义模板', { exact: true }).click();
  await page.getByLabel('导入 YAML 文件').setInputFiles({
    name: 'invalid.yml',
    mimeType: 'text/yaml',
    buffer: Buffer.from('secret: fake-private-value'),
  });
  await button('生成预览').click();
  await expect(page.getByText(/模板需要按月和定量/)).toBeVisible();
  await page.getByText('内置模板', { exact: true }).click();
  await button('生成预览').click();
  await expect(page.getByText('替换项')).toBeVisible();
  const canceled = page.waitForResponse((r) => r.url().endsWith('/cancel'));
  await button('取消').click();
  expect((await canceled).status()).toBe(204);
  await button('初始化配置').click();
  await button('生成预览').click();
  await button('确认应用').click();
  await expect(page.getByText('已保存，待手动重载')).toBeVisible();
  await button('添加订阅').click();
  await page.getByPlaceholder('订阅名称').fill('Demo');
  const url = page.getByPlaceholder('https://example.com/subscription');
  await url.fill('invalid');
  await page.getByText('定量', { exact: true }).click();
  await button('保存订阅').click();
  await expect(page.getByText(/请提供有效的订阅名称/)).toBeVisible();
  await url.fill('https://example.invalid/demo');
  const submitted = page.waitForResponse((r) => r.url().endsWith('/providers') && r.request().method() === 'POST');
  await button('保存订阅').click();
  const response = await submitted;
  expect(response.status()).toBe(204);
  await expect(page.getByText('定量・Demo', { exact: true })).toBeVisible();
  await button('改地址').click();
  const hidden = page.getByPlaceholder('原地址已隐藏，留空保留');
  await expect(hidden).toHaveValue('');
  await hidden.fill('https://example.invalid/updated');
  await button('保存订阅').click();
  await button('改地址').click();
  await expect(hidden).toHaveValue('');
  await button('保存订阅').click();
  await button('删除').click();
  await expect(page.getByText(/最后一条订阅.*REJECT/)).toBeVisible();
  await expect(page.getByText('受影响分组')).toBeVisible();
  await button('确认删除').click();
  await expect(page.getByText('暂无订阅')).toBeVisible();
  await button('回滚上一版').click();
  await button('确认应用').click();
  await expect(page.getByText('定量・Demo', { exact: true })).toBeVisible();

  await button('管理实例').click();
  await button('退出管理').click();
  await button('确认应用').click();
  await button('使用模板接管').click();
  await button('生成预览').click();
  await expect(page.getByText(/应用后订阅.*定量・Demo/)).toBeVisible();
  await button('确认应用').click();
  await button('管理实例').click();
  await host.fill(controller);
  await button('测试连接').click();
  await expect(page.getByText('已连接 · vTest')).toBeVisible();
  await page.getByPlaceholder('https://panel.example.com/ui/').fill(controller + '/ui/');
  await page.getByPlaceholder('例如 /config/mihomo/config.yaml').fill('/peer/config.yaml');
  await button('保存实例').click();
  const panel = page.getByRole('link', { name: '打开面板' });
  await expect(panel).toHaveAttribute('href', controller + '/ui/');
  await expect(panel).toHaveAttribute('target', '_blank');
  await button('重载并核实').click();
  await expect(page.getByText('运行中', { exact: true })).toBeVisible();
  await button('更新节点').click();
  await expect(page.getByText(/定量 · 2 个节点/)).toBeVisible();
  await button('添加订阅').click();
  await page.getByPlaceholder('订阅名称').fill('Empty');
  await url.fill('https://example.invalid/empty');
  await button('保存订阅').click();
  await expect(page.getByText(/订阅源异常/)).toBeVisible();
  await expect(page.getByText('零节点')).toBeVisible();
  await page.locator('.n-list-item').filter({ hasText: '按月・Empty' }).getByRole('button', { name: '删除' }).click();
  await button('确认删除').click();
  await expect(page.getByText('按月・Empty', { exact: true })).toHaveCount(0);
  await page.reload();
  await expect(page.getByText('定量・Demo', { exact: true })).toBeVisible();
  await expect(page.getByText(/example.invalid/)).toHaveCount(0);

  // 同一个运行内核也可单独登记为只读连接，不能继承另一个实例的本地写权限。
  const panelURL = new URL('/api/health', page.url()).href;
  await button('管理实例').click();
  await button('新建实例').click();
  await page.getByPlaceholder('实例名称').fill('仅连接控制器');
  await host.fill(controller);
  await page.getByLabel('本地启动文件路径').clear();
  await page.getByPlaceholder('https://panel.example.com/ui/').fill(panelURL);
  await button('保存实例').click();
  await expect(page.getByText(/请共享并挂载启动文件的父目录/)).toBeVisible();
  await expect(page.getByText('只读', { exact: true })).toBeVisible();
  await expect(page.getByText('定量・Demo', { exact: true })).toBeVisible();
  await expect(page.getByText(/定量 · 2 个节点/)).toBeVisible();
  for (const name of ['初始化配置', '使用模板接管', '添加订阅', '更新节点', '改地址', '删除']) {
    await expect(button(name)).toHaveCount(0);
  }
  const opened = page.waitForEvent('popup');
  await panel.click();
  const panelPage = await opened;
  await expect(panelPage).toHaveURL(panelURL);
  await panelPage.close();
  await page.getByLabel('切换实例').click();
  await page.getByText('本地 Mihomo', { exact: true }).click();
  await expect(button('添加订阅')).toBeEnabled();
  await expect(panel).toHaveAttribute('href', controller + '/ui/');
  await page.setViewportSize({ width: 375, height: 800 });
  await expect(button('改地址')).toBeVisible();
  expect(await page.locator('.mihomo').evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
});

test('Mihomo 多实例切换、迁移决定和外部修改保护', async ({ page, request }) => {
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  const file = join(process.env.NB_TEST_ROOT!, 'migration.yaml');
  await writeFile(
    file,
    [
      'mixed-port: 7890',
      'proxies: [{name: local, type: direct}]',
      'proxy-providers:',
      '  Legacy: {type: http, url: https://example.invalid/legacy, header: {X-Test: [test-private]}}',
      '  Local: {type: file, path: other.yaml}',
      '',
    ].join('\n'),
    { flag: 'wx' },
  );
  const remote = await request.post('/api/settings/mihomo/instances', {
    data: { name: '远端只读', controller: process.env.NB_TEST_MIHOMO },
  });
  expect(remote.status()).toBe(201);
  await page.goto('/settings/mihomo');
  await button('管理实例').click();
  await button('新建实例').click();
  await page.getByPlaceholder('实例名称').fill('本地迁移');
  await page.getByLabel('本地启动文件路径').fill(file);
  await button('保存实例').click();
  await button('使用模板接管').click();
  await button('生成预览').click();
  await expect(button('确认应用')).toHaveCount(0);
  await expect(page.getByText(/test-private|example\.invalid/)).toHaveCount(0);
  await page.getByText('保留现有静态节点').click();
  await page.getByLabel('Legacy 计费类型').click();
  await page.getByText('按月', { exact: true }).click();
  await page.getByLabel('Legacy 处理方式').click();
  await page.getByText('保留地址并按模板重置定制项').click();
  await page.getByRole('checkbox', { name: '舍弃订阅「Local」' }).click();
  await button('重新预览').click();
  await expect(page.getByText(/将舍弃.*Local/)).toBeVisible();
  await button('确认应用').click();
  await expect(page.getByText('按月・Legacy', { exact: true })).toBeVisible();
  // 用项目模板生成可识别的升级版本，直接核对磁盘上的订阅及新模板选项。
  const original = await readFile(file, 'utf8');
  const template = await readFile('../internal/mihomo/mihomo-provider-template.yaml', 'utf8');
  await button('管理实例').click();
  await button('更新模板 / 导入自定义模板').click();
  await page.getByText('自定义模板', { exact: true }).click();
  await page.getByLabel('导入 YAML 文件').setInputFiles({
    name: 'upgrade.yaml',
    mimeType: 'text/yaml',
    buffer: Buffer.from(template.replaceAll('interval: 3600', 'interval: 7211')),
  });
  await button('生成预览').click();
  await expect(page.getByText(/应用后订阅.*按月・Legacy/)).toBeVisible();
  expect((await readFile(file, 'utf8')) === original).toBe(true);
  const confirmed = page.waitForResponse((r) => r.url().endsWith('/confirm') && r.request().method() === 'POST');
  await button('确认应用').click();
  expect((await confirmed).status()).toBe(200);
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(button('添加订阅')).toBeEnabled();
  const upgraded = await readFile(file, 'utf8');
  expect(upgraded.includes('interval: 7211')).toBe(true);
  expect(upgraded.includes('https://example.invalid/legacy')).toBe(true);
  expect(upgraded.includes('example.com/monthly-subscription')).toBe(false);
  await appendFile(file, '\nsecret: external-test-private\n');
  await button('刷新实例状态').click();
  await expect(page.getByText('配置已被外部修改')).toBeVisible();
  await expect(page.getByText(/变化字段.*secret/)).toBeVisible();
  await expect(page.getByText(/external-test-private/)).toHaveCount(0);
  await expect(button('改地址')).toBeDisabled();
  await expect(button('重新预览并接管')).toBeVisible();
  await button('保留外部配置并退出管理').click();
  await button('确认应用').click();
  await expect(button('使用模板接管')).toBeVisible();
  expect(await readFile(file, 'utf8')).toContain('secret: external-test-private');
  await page.locator('.instance-select').click();
  await page.getByText('远端只读', { exact: true }).click();
  await expect(page.getByText(/请共享并挂载启动文件的父目录/)).toBeVisible();
  await expect(button('打开面板')).toBeDisabled();
  await expect(button('使用模板接管')).toHaveCount(0);
  await expect(button('添加订阅')).toHaveCount(0);
});

test('在实际后端保存手动代理后同一张封面立即恢复', async ({ page }) => {
  const proxy = process.env.NB_TEST_PROXY!;
  expect(proxy).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
  const coverPath = '/api/torrents/test-site/1/cover';
  const failed = page.waitForResponse((response) => response.url().endsWith(coverPath));
  await page.goto('/media');
  expect((await failed).status()).toBe(404);
  await expect(page.locator('.media-poster-placeholder').first()).toBeVisible();
  await page.getByRole('link', { name: '网络代理', exact: true }).click();
  await page.getByText('手动代理', { exact: true }).click();
  await page.getByPlaceholder(/http:.*7890/).fill(proxy);
  await page.getByRole('button', { name: '保存网络设置' }).click();
  await expect(page.getByText('网络代理设置已保存')).toBeVisible();
  const success = page.waitForResponse((response) => response.url().endsWith(coverPath));
  await page.getByRole('link', { name: '站点', exact: true }).click();
  expect((await success).status()).toBe(200);
  const image = page.getByRole('img', { name: 'Local browser', exact: true });
  await expect.poll(() => image.evaluate((node: HTMLImageElement) => node.naturalWidth)).toBe(8);
});

test('全部视频仅对多视频任务并排显示封面和截图，悬停放大截图', async ({ page }) => {
  await page.goto('/videos');
  const single = page.getByRole('link', { name: '播放 sample video.mp4', exact: true });
  await expect(single.locator('img')).toHaveCount(1);
  const episode = page.getByRole('link', { name: '播放 episode 1.mp4', exact: true });
  const images = episode.locator('img');
  await expect(images).toHaveCount(2);
  await expect
    .poll(() => images.evaluateAll((els: HTMLImageElement[]) => els.every((img) => img.naturalWidth > 0)))
    .toBe(true);
  const frameRatio = () => images.last().evaluate((img) => img.clientWidth / img.parentElement!.clientWidth);
  await expect.poll(frameRatio).toBeCloseTo(0.65, 2);
  await episode.hover();
  await expect.poll(frameRatio).toBe(1);
  await single.hover();
  await expect.poll(frameRatio).toBeCloseTo(0.65, 2);
});

test('站点、全部视频和媒体库独立导航，库外 qB 视频可按文件播放', async ({ page, context }) => {
  const requests: string[] = [];
  page.on('request', (request) => {
    if (request.url().includes('/api/torrents?')) requests.push(request.url());
  });
  await page.goto('/media');
  await expect(page.getByRole('heading', { name: '站点', exact: true })).toBeVisible();
  await expect(page.locator('.media-item')).toHaveCount(1);
  await expect(page.getByText('Browser only')).toHaveCount(0);
  expect(requests.length).toBeGreaterThan(0);
  expect(requests.some((url) => new URL(url).searchParams.has('include_qb_videos'))).toBeFalsy();
  await page.getByRole('link', { name: '全部视频', exact: true }).click();
  await expect(page).toHaveURL(/\/videos$/);
  await expect(page.locator('.video-card')).toHaveCount(5);
  const qb = page.getByRole('link', { name: '播放 sample video.mp4', exact: true });
  await expect(qb).toBeVisible();
  const href = await qb.getAttribute('href');
  expect(href).toContain('/play/qb/' + process.env.NB_TEST_VIDEO_HASH);
  expect(new URL(href!, page.url()).searchParams.get('file')).toBe('Browser only/sample video.mp4');
  await expect.poll(() => qb.locator('img').evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(40);
  const newTab = context.waitForEvent('page');
  await qb.click();
  const player = await newTab;
  await expect(player.getByRole('link', { name: '返回全部视频' })).toBeVisible();
  await expect(player.locator('video').first()).toBeAttached();
  const title = player.locator('.playback-description h1');
  await expect(title).toBeVisible();
  await expect(player.getByRole('button', { name: '展开标题' })).toBeHidden();
  // 用长文本和不同视口验证真实播放器的折叠与展开，不改动后端文件名。
  await title.evaluate((el) => (el.textContent = '测试超长播放标题和换行 '.repeat(20)));
  for (const width of [1040, 375]) {
    await player.setViewportSize({ width, height: 800 });
    await expect(player.getByRole('button', { name: '展开标题' })).toBeVisible();
    expect(await title.evaluate((el) => el.clientHeight <= 2 * parseFloat(getComputedStyle(el).lineHeight) + 1)).toBe(
      true,
    );
    await player.getByRole('button', { name: '展开标题' }).click();
    expect(await title.evaluate((el) => el.scrollHeight <= el.clientHeight + 1)).toBe(true);
    await player.getByRole('button', { name: '收起标题' }).click();
  }
  await player.close();
  await page.getByText('全部来源', { exact: true }).click();
  await page.locator('.n-base-select-option').filter({ hasText: '无 qB 任务' }).click();
  await expect(page.locator('.video-card')).toHaveCount(2);
  await expect(page).toHaveURL(/source=local/);
  await page.getByPlaceholder('搜索视频、种子或路径').fill('part 10');
  await expect(page.locator('.video-card')).toHaveCount(1);
  await page.reload();
  await expect(page.getByRole('link', { name: '播放 part 10.mp4' })).toBeVisible();
  await page.getByRole('navigation').getByRole('link', { name: '媒体库', exact: true }).click();
  await expect(page).toHaveURL(/\/libraries$/);
  await expect(page.locator('.video-grid')).toHaveCount(0);
  await expect(page.getByText('Local browser library', { exact: true }).first()).toBeVisible();
});

test('MKV 兼容音频实际输出，暂停和跨片段定位时字幕跟随视频', async ({ page }) => {
  await page.addInitScript(() => {
    // 在真实输出链路旁接频谱分析器，不替换解码或播放。
    const create = AudioContext.prototype.createGain;
    AudioContext.prototype.createGain = function () {
      const gain = create.call(this);
      const analyser = this.createAnalyser();
      gain.connect(analyser);
      analyser.smoothingTimeConstant = 0;
      const samples = new Float32Array(analyser.frequencyBinCount);
      Object.assign(window, {
        tone: () => {
          analyser.getFloatFrequencyData(samples);
          const peak = Math.max(...samples);
          if (peak < -70) return 0;
          return Math.round((samples.indexOf(peak) * this.sampleRate) / analyser.fftSize / 100);
        },
      });
      return gain;
    };
  });
  const path = encodeURIComponent(process.env.NB_TEST_MKV!);
  await page.goto('/play/file?path=' + path);
  const video = page.locator('video').first();
  await expect(video).toBeVisible();
  await page.locator('h1').first().click();
  await video.evaluate((v: HTMLVideoElement) => v.play());
  const tone = () => page.evaluate(() => (window as unknown as { tone?: () => number }).tone?.());
  await expect.poll(tone).toBe(4);
  await expect(page.locator('.art-control-fullscreen')).toHaveCount(1);
  const subtitle = page.locator('.art-subtitle');
  await expect(subtitle).toContainText('Opening');
  const details = page.locator('.playback-description');
  await expect(details).toContainText('未指定外挂字幕');
  await expect(details).not.toContainText('MKV 内嵌');
  await expect(details).not.toContainText('字幕 · 3');
  await video.evaluate((v: HTMLVideoElement) => {
    v.pause();
    v.currentTime = 13;
  });
  await expect.poll(tone).toBe(0);
  await expect(subtitle).toContainText('After seek');
  // 固定同一帧，比较大黑边、无黑边和恢复竖屏后的真实字幕位置。
  const player = page.locator('.art-video-player');
  for (const height of [720, 270, 640]) {
    await player.evaluate((el, h) => {
      el.style.width = '480px';
      el.style.height = h + 'px';
    }, height);
    await player.hover();
    await expect
      .poll(() =>
        player.evaluate((el) => {
          const v = el.querySelector('video')!;
          const rect = v.getBoundingClientRect();
          const text = el.querySelector('.art-subtitle')!.getBoundingClientRect();
          const progress = el.querySelector<HTMLElement>('.art-progress')!;
          const edge = rect.top + (rect.height + (rect.width * v.videoHeight) / v.videoWidth) / 2;
          const limit = el.getBoundingClientRect().top + progress.offsetTop;
          return rect.height > 300
            ? text.top >= edge && text.top <= edge + 12 && text.bottom <= limit + 1
            : Math.abs(text.bottom - limit) <= 1;
        }),
      )
      .toBe(true);
    if (height === 270) {
      await page.mouse.move(0, 0);
      await expect
        .poll(() =>
          player.evaluate(
            (el) =>
              el.getBoundingClientRect().bottom - el.querySelector('.art-subtitle')!.getBoundingClientRect().bottom,
          ),
        )
        .toBeLessThan(14);
    }
  }
  await player.evaluate((el) => {
    el.style.removeProperty('width');
    el.style.removeProperty('height');
  });
  await video.evaluate((v: HTMLVideoElement) => v.play());
  await expect.poll(tone).toBe(9);
  await page.locator('.art-video-player').click({ position: { x: 45, y: 45 } });
  const cueStart = () => video.evaluate((v: HTMLVideoElement) => v.textTracks[0]?.cues?.[1]?.startTime ?? 0);
  const before = await cueStart();
  await page.keyboard.press('BracketLeft');
  await expect.poll(cueStart).toBeCloseTo(before - 0.2, 2);
  await page.keyboard.press('BracketRight');
  await expect.poll(cueStart).toBeCloseTo(before, 2);
  await video.evaluate((v: HTMLVideoElement) => v.play());
  await expect.poll(tone).toBe(9);
  await video.evaluate((v: HTMLVideoElement) => {
    v.muted = true;
  });
  await expect.poll(tone).toBe(0);

  const saved = await page.request.put('/api/playback/external-subtitle', {
    data: { video_path: process.env.NB_TEST_MKV, subtitle_path: process.env.NB_TEST_SUBTITLE },
  });
  expect(saved.ok()).toBeTruthy();
  await page.reload();
  await expect(details).toContainText('外挂字幕 · test.srt');
  await expect(details).not.toContainText('MKV 内嵌');
  await details.getByRole('button', { name: '移除关联' }).click();
  await expect(details).toContainText('未指定外挂字幕');
});

test('手机原生及网页全屏返回时保留播放页', async ({ browser, baseURL }) => {
  const page = await browser.newPage({ ...devices['Pixel 5'], baseURL });
  try {
    await page.goto('/play/file?path=' + encodeURIComponent(process.env.NB_TEST_MKV!));
    const player = page.locator('.art-video-player');
    const toggle = player.locator('.art-control-fullscreenWeb');
    await expect(toggle).toBeVisible();
    const native = player.locator('.art-control-fullscreen');
    await expect(native).toBeVisible();
    const url = page.url();
    for (const size of [
      { width: 390, height: 844 },
      { width: 844, height: 390 },
    ]) {
      await page.setViewportSize(size);
      await toggle.tap();
      await expect(player).toHaveClass(/art-fullscreen-web/);
      await expect
        .poll(() =>
          player.evaluate((el) => {
            const box = el.getBoundingClientRect();
            return (
              !document.fullscreenElement &&
              Math.abs(box.width - innerWidth) < 2 &&
              Math.abs(box.height - innerHeight) < 2
            );
          }),
        )
        .toBe(true);
      await page.goBack();
      await expect(player).not.toHaveClass(/art-fullscreen-web/);
      await expect(page).toHaveURL(url);
      await native.tap();
      await expect(player).toHaveClass(/art-fullscreen\b/);
      await page.goBack();
      await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(false);
      await expect(page).toHaveURL(url);
    }
  } finally {
    await page.close();
  }
});

test('MKV 首次按浏览器语言选轨，手选和关闭在重载后保留且不同浏览器隔离', async ({ browser, baseURL }) => {
  const url = '/play/file?path=' + encodeURIComponent(process.env.NB_TEST_MKV!);
  for (const [locale, label] of [
    ['zh-TW', '繁體中文'],
    ['zh-CN', '简体中文'],
    ['de-DE', 'English'],
  ]) {
    const page = await browser.newPage({ baseURL, locale });
    try {
      await page.goto(url);
      const settings = page.locator('.art-control-setting');
      const subtitle = page.locator('.art-setting-item').filter({ has: page.getByText('字幕', { exact: true }) });
      const check = async (expected: string) => {
        await settings.click();
        await expect(subtitle).toContainText(expected);
      };
      await check(label);
      if (locale !== 'zh-TW') continue;
      await subtitle.click();
      await page.getByText('简体中文', { exact: true }).click();
      await page.reload();
      await check('简体中文');
      await subtitle.click();
      await page.locator('.art-settings').getByText('关闭', { exact: true }).click();
      await page.reload();
      await check('关闭');
      await page.locator('video').evaluate((video: HTMLVideoElement) => {
        video.pause();
        video.currentTime = 1;
      });
      await expect(page.locator('.art-subtitle')).toBeEmpty();
      await expect(page.locator('video track[src^="blob:"]')).toHaveCount(0);
      await page.goto('/play/file?path=' + encodeURIComponent(process.env.NB_TEST_OTHER_MKV!));
      await check('繁體中文');
      await page.goto(url);
      await check('关闭');
      await subtitle.click();
      await page.getByText('English', { exact: true }).click();
      await expect(page.locator('video track[src^="blob:"]')).toHaveCount(1);
    } finally {
      await page.close();
    }
  }
});
