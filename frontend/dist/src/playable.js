// 歌单点击时，跳过已经丢失的文件，避免把序号算到错误的曲目上。
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.PlayableList = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  function playableIndex(tracks, clickedIndex) {
    if (!Array.isArray(tracks) || clickedIndex < 0 || clickedIndex >= tracks.length) return -1;
    if (tracks[clickedIndex] && tracks[clickedIndex].missing) return -1;
    let index = 0;
    for (let i = 0; i < clickedIndex; i++) {
      if (!tracks[i] || !tracks[i].missing) index++;
    }
    return index;
  }

  return { playableIndex };
});
