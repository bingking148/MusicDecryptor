// 歌词高亮和海报摘录。时间轴来自后端解析结果。
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.LyricLines = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  function activeLyricIndex(lines, positionMs) {
    if (!Array.isArray(lines) || !lines.length) return -1;
    const position = Number(positionMs);
    if (!Number.isFinite(position)) return -1;
    let active = -1;
    for (let i = 0; i < lines.length; i++) {
      const time = Number(lines[i] && lines[i].timeMs);
      if (!Number.isFinite(time) || time < 0) continue;
      if (time <= position) active = i;
      else break;
    }
    return active;
  }

  function posterLines(lines, positionMs, maxLines) {
    const limit = Number.isFinite(maxLines) && maxLines > 0 ? Math.floor(maxLines) : 8;
    if (!Array.isArray(lines) || !lines.length) return [];
    let start = 0;
    const active = activeLyricIndex(lines, positionMs);
    if (active > 0) start = active;
    const out = [];
    for (let i = start; i < lines.length && out.length < limit; i++) {
      const text = String(lines[i] && lines[i].text || "").trim();
      if (text) out.push(text);
    }
    return out;
  }

  return { activeLyricIndex, posterLines };
});
