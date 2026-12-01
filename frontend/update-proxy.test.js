"use strict";

const assert = require("assert");
const fs = require("fs");
const path = require("path");

const root = __dirname;
const html = fs.readFileSync(path.join(root, "dist/index.html"), "utf8");
const main = fs.readFileSync(path.join(root, "dist/src/main.js"), "utf8");
const css = fs.readFileSync(path.join(root, "dist/src/style.css"), "utf8");

const input = html.match(/<input id="setUpdateProxy"[^>]*>/);
assert.ok(input, "偏好设置应有更新代理输入框");
assert.match(input[0], /placeholder="http:\/\/127\.0\.0\.1:7897"/);
assert.doesNotMatch(input[0], /\svalue=/);
assert.match(html, /id="btnClearUpdateProxy"/);
assert.match(css, /#setUpdateProxy::placeholder\s*\{[^}]*color:\s*var\(--text-faint\)/);
assert.match(css, /#setUpdateProxy::placeholder\s*\{[^}]*opacity:\s*1/);
assert.match(main, /updateProxy:\s*\$\("#setUpdateProxy"\)\.value\.trim\(\)/);
assert.match(main, /\$\("#setUpdateProxy"\)\.value = settings\.updateProxy \|\| ""/);
assert.doesNotMatch(main, /\$\("#setUpdateProxy"\)\.value = "http:\/\/127\.0\.0\.1:7897"/);

console.log("更新代理输入框使用灰色占位，留空时不会把默认地址写成实际内容");
