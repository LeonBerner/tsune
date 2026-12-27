import { expect, test } from "vitest";
import React from "react";
import { JobView } from "./page";
import { staticHtml } from "@/testing/dom";
import { JobGroup, JobState, PullRequestState, UserRole, getJob, job } from "@/testing/fixtures";

const now = new Date().toISOString();
const held = (init: Parameters<typeof job>[0]) => getJob({
  job: job({
    id: "j_1",
    title: "Run the linter in CI",
    repository: "owner/repo",
    pipeline: "default",
    state: JobState.PR_READY,
    createdAt: now,
    updatedAt: now,
    pullRequest: { number: 42, url: "https://github.com/owner/repo/pull/42", state: PullRequestState.OPEN, stateChangedAt: now },
    ...init,
  }),
  hold: "Left open: Tripwire: modifies CI workflow .github/workflows/ci.yml. https://github.com/owner/repo/pull/42",
});

test("the page of an eval job asks nobody to look at its pull request, because Tsune closes it", () => {
  const page = (init: Parameters<typeof job>[0]) => staticHtml(React.createElement(JobView, { detail: held(init), role: UserRole.ADMIN }));
  const asked = page({ source: "web", group: JobGroup.NEEDS_PERSON });
  expect(asked).toContain("data-merge-held");
  expect(asked).toContain("Needs you");

  const replay = page({ source: "eval", group: JobGroup.WORKING });
  expect(replay).not.toContain("data-merge-held");
  expect(replay).not.toContain("waits for a person");
  expect(replay).not.toContain("Needs you");
  expect(replay, "the pull request stays on the page").toContain("https://github.com/owner/repo/pull/42");
});
