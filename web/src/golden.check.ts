// Build-time check of the JSON contract; emits nothing (tsconfig.check.json).
// The golden files are written by the Go test TestBridge_GoldenSnapshot:
// a mid-run snapshot, an open (with a violation ahead), the snapshot at that
// violation (events with details), the version (with the mutation list), and
// a diff against correct code, and the client-operation history.
import mid from "../../bridge/testdata/snapshot-151-1500.json";
import opened from "../../bridge/testdata/open-151.json";
import violation from "../../bridge/testdata/violation-151.json";
import version from "../../bridge/testdata/version.json";
import diff from "../../bridge/testdata/diff-151.json";
import history from "../../bridge/testdata/history-151.json";
import type { Response } from "./api.js";

// Every field the Go side sends has the type api.ts expects...
export const typed: Response[] = [mid, opened, violation, version, diff, history];

// ...and api.ts knows every field the Go side sends: a key that is missing
// from the TypeScript type turns into `never` here and fails the assignment.
type Known<J, T> = J extends readonly (infer E)[]
  ? T extends readonly (infer F)[]
    ? Known<E, F>[]
    : never
  : J extends object
    ? { [K in keyof J]: K extends keyof T ? Known<J[K], NonNullable<T[K]>> : never }
    : J;
export const known1: Known<typeof mid, Response> = mid;
export const known2: Known<typeof opened, Response> = opened;
export const known3: Known<typeof violation, Response> = violation;
export const known4: Known<typeof version, Response> = version;
export const known5: Known<typeof diff, Response> = diff;
export const known6: Known<typeof history, Response> = history;
