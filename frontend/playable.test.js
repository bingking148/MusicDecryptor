"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const { playableIndex } = require("./dist/src/playable.js");

test("丢失的曲目不占用播放序号", () => {
  const tracks = [
    { path: "a", missing: true },
    { path: "b", missing: false },
    { path: "c", missing: true },
    { path: "d", missing: false },
  ];
  assert.equal(playableIndex(tracks, 0), -1);
  assert.equal(playableIndex(tracks, 1), 0);
  assert.equal(playableIndex(tracks, 3), 1);
  assert.equal(playableIndex(tracks, 4), -1);
});
