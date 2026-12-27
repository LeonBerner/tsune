import { expect, test } from "vitest";
import React from "react";
import { GateJobs } from "./gate-jobs";
import { staticHtml } from "@/testing/dom";
import { gate } from "@/testing/fixtures";

const says = (trigger: object) => staticHtml(React.createElement(GateJobs, { triggers: gate({ triggers: [{ step: "deploy", ...trigger }] } as never).triggers })).replace(/<[^>]*>/g, "");

test("a trigger step with a fixed pipeline names its job, and no file", () => {
  const text = says({ jobs: [{ repo: "acme/api", pipeline: "deploy", prompt: "Ship it.", vars: { target: "production" } }] });
  expect(text).toMatch(/^Approving starts 1 job from step deploy/);
  expect(text).toContain("target=production");
});

test("a trigger step with a fixed pipeline that cannot start says why, and does not say that it fails", () => {
  const text = says({ invalid: "missing required vars: target" });
  expect(text).toContain("deploy will start no job. missing required vars: target");
  expect(text).not.toContain("fail");
});
