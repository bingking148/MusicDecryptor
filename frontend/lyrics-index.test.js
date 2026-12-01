"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const { activeLyricIndex, posterLines } = require("./dist/src/lyrics-index.js");

const synced = [
  { timeMs: 1000, text: "第一句" },
  { timeMs: 2500, text: "第二句" },
  { timeMs: 4000, text: "第三句" },
];

test("还没到第一句时不高亮", () => {
  assert.equal(activeLyricIndex(synced, 0), -1);
  assert.equal(activeLyricIndex(synced, 1000), 0);
  assert.equal(activeLyricIndex(synced, 3000), 1);
  assert.equal(activeLyricIndex([{ timeMs: -1, text: "无时间轴" }], 1000), -1);
});

test("海报从当前句开始摘录", () => {
  assert.deepEqual(posterLines(synced, 2600, 2), ["第二句", "第三句"]);
  assert.deepEqual(posterLines([{ timeMs: -1, text: "甲" }, { timeMs: -1, text: "乙" }], 0, 8), ["甲", "乙"]);
  assert.deepEqual(posterLines([], 0, 8), []);
});
