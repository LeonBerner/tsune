import { expect, test } from "@playwright/test";
import { loadScenario, respond } from "./fixtures.js";
import { hold, middle, open, until, viewports } from "./app.js";

const fixtures = loadScenario("factory");
const firstCommit = "5c0f3b9a7e21d4866b1f0c9de8a27354f1b6d90e";
const secondCommit = "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432";
const refused = { code: "failed_precondition", message: "the merge gate judged another commit since you read pull request #1287, so read it again" };

// The control plane of a job whose merge gate already judged a second commit, once the dialog shows the first.
async function judgedAgain(page) {
  const named = [];
  await page.route(url => url.pathname.startsWith("/api/tsune.v1.JobService/") && !url.pathname.includes("/Watch"), async route => {
    const request = route.request();
    const { pathname } = new URL(request.url());
    const send = (status, body) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (pathname.endsWith("/MergePullRequest")) {
      const { headSha } = request.postDataJSON();
      named.push(headSha);
      return headSha === secondCommit ? send(200, {}) : send(400, refused);
    }
    const { status, body } = respond(fixtures, request.method(), request.url(), request.postData() ?? undefined);
    const answer = structuredClone(body);
    if (named.length && answer.job?.id === "j_review") {
      answer.runs.push({ ...answer.runs[0], id: "run_review_2", headSha: secondCommit });
      answer.hold = "Left open: merge gate requires human review (high risk): Drops a column.";
    }
    return send(status, answer);
  });
  return named;
}

async function opened(page, hash) {
  await open(page, hash);
  const named = await judgedAgain(page);
  await page.getByRole("button", { name: "Merge", exact: true }).first().click();
  await expect(page.locator("[data-merge-dialog]")).toContainText(firstCommit.slice(0, 7));
  await hold(page);
  return named;
}

for (const [viewport, size] of Object.entries(viewports)) {
  test.describe(viewport, () => {
    test.use({ viewport: size });

    for (const [name, hash] of Object.entries({ "the job page": "#/jobs/j_review", Home: "#/home" })) {
      test(`a second click in the dialog on ${name} does not merge the commit that replaced the first`, async ({ page }) => {
        const named = await opened(page, hash);
        const dialog = page.locator("[data-merge-dialog]");
        const merge = dialog.getByRole("button", { name: "Merge pull request" });
        await page.mouse.click(...await middle(merge));
        await until(page, () => expect(dialog).toContainText(secondCommit.slice(0, 7), { timeout: 1 }));
        await expect(dialog.getByRole("alert")).toContainText("since you read");
        await page.mouse.click(...await middle(merge));
        await page.clock.runFor(300);
        await page.mouse.click(...await middle(merge));
        expect(named).toEqual([firstCommit]);

        await page.clock.runFor(2000);
        await page.mouse.click(...await middle(merge));
        await until(page, () => expect(named).toEqual([firstCommit, secondCommit]));
      });

      test(`the keyboard stays in the dialog on ${name} when another commit comes, and on no button`, async ({ page }) => {
        const named = await opened(page, hash);
        const dialog = page.locator("[data-merge-dialog]");
        await dialog.getByRole("button", { name: "Merge pull request" }).focus();
        await page.keyboard.press("Enter");
        await until(page, () => expect(dialog).toContainText(secondCommit.slice(0, 7), { timeout: 1 }));
        await page.keyboard.press("Enter");
        await page.clock.runFor(2000);
        await page.keyboard.press("Enter");
        const focused = await dialog.evaluate(shown => ({ inside: shown.contains(document.activeElement), tag: document.activeElement?.tagName }));
        expect(focused.inside).toBe(true);
        expect(focused.tag).not.toBe("BUTTON");
        expect(named).toEqual([firstCommit]);
      });
    }
  });
}
