import { test, expect, type Page, type APIRequestContext } from '@playwright/test';
import * as fs from 'node:fs';
import * as path from 'node:path';

// 会話のトップページの panel の節 (cc-pages panel が書く panel.json) と、開いたタブの
// 自動の読み直し (SSE) の e2e。
//
// テストは CI では playwright の image の中で走り、cc-pages の binary を持たない。そこで
// `cc-pages panel` が書くのと同じ形 (panel.json と panel-media/) を、serve が読む fixture の
// root にテストの中で書き、serve に会話を読み直させる (POST /_/touch/<dir>。cc-pages panel が
// 送る知らせと同じ)。会話は fixture に置かず、テストの間だけ作って消す (fixture の会話の
// 数や並びを変えない。last_seen を fixture の会話より古くして、一覧の頭を取らない)。

const DIR = '20251201-e2epanel';
const SESSION_DIR = path.join(__dirname, 'fixtures', 'root', 'sessions', DIR);
const SESSION_URL = `/p/${DIR}/`;
const SHOTS = path.join(__dirname, 'screenshots');
const FIG = '0a1b2c3d4e5f-route.svg';

const figure = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 460 300" width="1840" height="1200">
<rect width="460" height="300" fill="#1e2127"/>
<rect x="20" y="110" width="108" height="80" rx="8" fill="#2c313a" stroke="#61afef"/>
<rect x="170" y="110" width="120" height="80" rx="8" fill="#2c313a" stroke="#61afef"/>
<rect x="332" y="110" width="108" height="80" rx="8" fill="#2c313a" stroke="#e5c07b"/>
<text x="74" y="155" fill="#abb2bf" font-size="16" text-anchor="middle">A</text>
<text x="230" y="155" fill="#abb2bf" font-size="16" text-anchor="middle">B</text>
<text x="386" y="155" fill="#abb2bf" font-size="16" text-anchor="middle">C</text>
</svg>`;

function panel(title: string) {
  return {
    version: 1,
    title,
    updated: '12/01 15:20',
    questions: [
      {
        id: 'merge-12',
        short: '#12',
        title: 'demo-repo #12 を merge してよいか',
        body: '**CI は通った**',
        options: [
          { label: 'merge する', recommended: true, answer: '#12 -> merge する' },
          { label: 'まだしない', desc: '差分を見てから決める', answer: '#12 -> まだ merge しない' },
        ],
      },
    ],
    sections: [
      {
        type: 'qa',
        id: 'qa',
        title: 'Q&A',
        items: [{ id: 'qa-1', q: '子 E は何を直している?', at: '12/01 15:15', a: '- **直しているもの**\n  - ツールの `--dry-run`', open: true }],
      },
      {
        type: 'work',
        id: 'work',
        title: 'チケット・進み具合・PR',
        rows: [
          {
            title: '見本の作業 (この会話)',
            who: 'ハブ',
            children: [
              {
                id: 'E',
                title: 'ツールを直す',
                who: '子 E · host/t13',
                steps: [
                  { label: 'PR', state: 'done' },
                  { label: 'merge', state: 'active' },
                  { label: '当てる', state: 'todo' },
                ],
                children: [
                  { kind: 'pr', id: 'demo-repo#12', title: 'ツールを直す', url: 'https://github.com/example/demo-repo/pull/12', state: 'open', ci: 'pass', note: 'merge を聞いている' },
                ],
              },
            ],
          },
        ],
      },
      { type: 'markdown', id: 'now', title: 'いま', text: '- **待っていること**\n  - 子 E の **#12** の merge' },
      {
        type: 'image',
        id: 'r1',
        title: '図',
        src: `panel-media/${FIG}`,
        width: 460,
        height: 300,
        caption: 'A から B を通って C へ',
        marks: [{ kind: 'pulse', x: 330, y: 108, w: 112, h: 84, radius: 8, period: 1600, color: '#e5c07b' }],
      },
      { type: 'future-thing', id: 'fx', title: '知らない節', foo: [1, 2] },
    ],
  };
}

async function writePanel(request: APIRequestContext, title: string) {
  fs.writeFileSync(path.join(SESSION_DIR, 'panel.json'), JSON.stringify(panel(title), null, 2));
  const res = await request.post(`/_/touch/${DIR}`);
  expect(res.status()).toBe(204);
}

test.beforeAll(async ({ request }) => {
  fs.rmSync(SESSION_DIR, { recursive: true, force: true });
  fs.mkdirSync(path.join(SESSION_DIR, 'panel-media'), { recursive: true });
  fs.writeFileSync(
    path.join(SESSION_DIR, 'session.json'),
    JSON.stringify({
      schema: 1,
      session_id: 'e2e-panel',
      dir: DIR,
      first_seen: '2025-12-01T00:00:00Z',
      last_seen: '2025-12-01T00:00:00Z',
    }),
  );
  fs.writeFileSync(path.join(SESSION_DIR, 'panel-media', FIG), figure);
  await writePanel(request, 'ハブ: 見本の作業');
});

test.afterAll(async ({ request }) => {
  fs.rmSync(SESSION_DIR, { recursive: true, force: true });
  await request.post(`/_/touch/${DIR}`);
});

const panelSection = (page: Page) => page.locator('section.panel');

async function expectPanel(page: Page) {
  await expect(panelSection(page).locator('.panel-head h2')).toHaveText('ハブ: 見本の作業');
  await expect(panelSection(page).locator('details.questions summary')).toHaveText('問い (1)');
  await expect(panelSection(page).getByText('Q. 子 E は何を直している?')).toBeVisible();
  await expect(panelSection(page).locator('li.step.s-active')).toHaveText('merge');
  await expect(panelSection(page).getByRole('link', { name: 'demo-repo#12' })).toHaveAttribute(
    'href',
    'https://github.com/example/demo-repo/pull/12',
  );
  // 図は panel-media/ から配られて読める
  const img = panelSection(page).locator('figure.pimg img');
  await expect(img).toBeVisible();
  expect(await img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeGreaterThan(0);
  // 知らない節は畳んで出す (壊れない)
  await expect(panelSection(page).locator('details.t-unknown')).not.toHaveAttribute('open', '');
  // panel はページの一覧より上
  const listTop = await page.getByRole('heading', { name: 'ページ', exact: true }).evaluate((el) => el.getBoundingClientRect().top);
  const panelTop = await panelSection(page).evaluate((el) => el.getBoundingClientRect().top);
  expect(panelTop).toBeLessThan(listTop);
}

for (const scheme of ['light', 'dark'] as const) {
  test.describe(scheme, () => {
    test.use({ colorScheme: scheme, viewport: { width: 400, height: 900 } });

    test(`狭い幅の panel (${scheme})`, async ({ page }) => {
      await page.goto(`/s/e2e-panel/`);
      await expect(page).toHaveURL(new RegExp(`${SESSION_URL}$`));
      await expectPanel(page);
      // 400px で横にはみ出さない
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      expect(overflow).toBeLessThanOrEqual(0);
      const n = scheme === 'light' ? '12' : '13';
      await page.screenshot({ path: path.join(SHOTS, `${n}-session-panel-${scheme}.png`), fullPage: true });
    });
  });
}

test('panel が変わると、開いたタブが読み直す (スクロールと開け閉めを保つ)', async ({ page, request }) => {
  await page.setViewportSize({ width: 400, height: 500 });
  await page.goto(SESSION_URL);
  await expectPanel(page);
  await expect(page.locator('.live-state')).toHaveText(/自動更新/);

  // ページ全体を読み直していないことを見る印と、ユーザーの手の開け閉め・スクロール
  await page.evaluate(() => ((window as unknown as { __mark: number }).__mark = 7));
  await panelSection(page).locator('details[data-key="s:qa"] > summary').click();
  await expect(panelSection(page).locator('details[data-key="s:qa"]')).not.toHaveAttribute('open', '');
  await page.evaluate(() => window.scrollTo(0, 300));

  try {
    await writePanel(request, 'ハブ: 書き換えた');
    await expect(panelSection(page).locator('.panel-head h2')).toHaveText('ハブ: 書き換えた', { timeout: 10_000 });
    expect(await page.evaluate(() => (window as unknown as { __mark?: number }).__mark)).toBe(7);
    expect(await page.evaluate(() => window.scrollY)).toBe(300);
    await expect(panelSection(page).locator('details[data-key="s:qa"]')).not.toHaveAttribute('open', '');
  } finally {
    await writePanel(request, 'ハブ: 見本の作業');
  }
});
