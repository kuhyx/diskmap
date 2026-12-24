import assert from "node:assert/strict";
import { test } from "node:test";
import { buildTree, remove, view } from "./tree.js";

const make = () => buildTree("/data", [["a/x", 5], ["a/y", 7], ["b", 20], ["c", 1]]);

test("sums, counts and biggest-first order", () => {
  const v = view(make(), "/data", 2, 10);
  assert.deepEqual([v.size, v.count], [33, 6]);
  assert.deepEqual(v.kids.map((k) => k.path), ["/data/b", "/data/a", "/data/c"]);
  assert.deepEqual(v.kids[1].kids.map((k) => k.name), ["y", "x"]);
});

test("the limit folds the rest into more", () => {
  const v = view(make(), "/data", 1, 1);
  assert.deepEqual([v.kids.length, v.more, v.moreSize], [1, 2, 13]);
});

test("remove updates each parent; root and unknown paths are refused", () => {
  const t = make();
  assert.equal(remove(t, "/data/a/y").ok, true);
  assert.deepEqual([t.size, t.count, view(t, "/data/a", 1, 9).size], [26, 5, 5]);
  assert.equal(remove(t, "/data").ok, false);
  assert.equal(remove(t, "/data/a/y").ok, false);
  assert.equal(view(t, "/elsewhere", 1, 9), null);
});
