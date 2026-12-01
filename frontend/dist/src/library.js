// 本地曲库、迷你播放器、整理、歌单和海报。
(function () {
  const VOLUME_KEY = "musicDecryptor.volume.v1";
  const VIZ_KEY = "musicDecryptor.visualizer.v1";
  let $ = (selector) => document.querySelector(selector);
  let app, rt, toast, esc, fmtSize, normalizeUserPath, errorText, pathKey;
  const audio = () => $("#playerAudio");
  const lib = {
    tracks: [],
    byId: new Map(),
    roots: [],
    libraryDir: "",
    outputDir: "",
    playlistDir: "",
    organizePrompt: false,
    notice: "",
    query: "",
    sort: "title",
    playback: null,
    lyrics: { lines: [], synced: false, source: "" },
    page: "home",
    seenCount: 0,
    lyricsOpen: false,
    dismissed: false,
    seeking: false,
    generation: 0,
    activeLyric: -1,
    viz: false,
    audioCtx: null,
    analyser: null,
    freq: null,
    raf: 0,
    recordedFor: "",
    tree: null,
    selected: null,
    daily: [],
    organizePaths: [],
    nameWait: null,
  };

  function start(ctx) {
    $ = ctx.$;
    app = ctx.app;
    rt = ctx.rt;
    toast = ctx.toast;
    esc = ctx.esc;
    fmtSize = ctx.fmtSize;
    normalizeUserPath = ctx.normalizeUserPath;
    errorText = ctx.errorText;
    pathKey = window.pathCompareKey || ((value) => String(value || "").replace(/\//g, "\\").toLowerCase());
    bind();
    const stored = Number(localStorage.getItem(VOLUME_KEY));
    const volume = Number.isFinite(stored) ? stored : 80;
    $("#playerVolume").value = String(volume);
    audio().volume = Math.min(1, Math.max(0, volume / 100));
    lib.viz = localStorage.getItem(VIZ_KEY) === "1";
    $("#btnViz").classList.toggle("is-on", lib.viz);
    $("#btnViz").setAttribute("aria-pressed", lib.viz ? "true" : "false");
    rt.EventsOn("library:updated", (payload) => applyView(payload && payload.view ? payload.view : payload, payload && payload.reason));
    return refresh(true);
  }

  function bind() {
    $("#btnLibraryFolder").addEventListener("click", chooseLibraryDir);
    $("#btnLibraryOpen").addEventListener("click", openLibraryDir);
    $("#btnLibraryRefresh").addEventListener("click", () => refresh(true));
    $("#btnLibraryOrganize").addEventListener("click", () => openOrganize(visibleTracks().map((track) => track.path)));
    $("#librarySearch").addEventListener("input", () => { lib.query = $("#librarySearch").value.trim(); renderTracks(); });
    $("#librarySort").addEventListener("change", () => { lib.sort = $("#librarySort").value; renderTracks(); });
    $("#libraryList").addEventListener("click", onTrackClick);
    $("#btnPrev").addEventListener("click", previous);
    $("#btnPlay").addEventListener("click", togglePlay);
    $("#btnNext").addEventListener("click", next);
    $("#btnLyrics").addEventListener("click", () => setLyricsOpen(!lib.lyricsOpen, true));
    $("#btnCloseLyrics").addEventListener("click", () => setLyricsOpen(false, true));
    $("#btnPoster").addEventListener("click", openPoster);
    $("#btnViz").addEventListener("click", toggleViz);
    $("#btnAddPlaylist").addEventListener("click", addCurrentToPlaylist);
    $("#playerSeek").addEventListener("input", () => { lib.seeking = true; $("#playerTime").textContent = fmtMedia(Number($("#playerSeek").value)); });
    $("#playerSeek").addEventListener("change", () => {
      const player = audio();
      if (Number.isFinite(player.duration)) player.currentTime = Number($("#playerSeek").value);
      lib.seeking = false;
    });
    $("#playerVolume").addEventListener("input", () => {
      const value = Number($("#playerVolume").value);
      audio().volume = Math.min(1, Math.max(0, value / 100));
      localStorage.setItem(VOLUME_KEY, String(value));
    });
    const player = audio();
    player.addEventListener("play", () => { setPlaying(true); startViz(); });
    player.addEventListener("pause", () => { setPlaying(false); stopViz(); });
    player.addEventListener("ended", onEnded);
    player.addEventListener("timeupdate", onTime);
    player.addEventListener("loadedmetadata", () => {
      const duration = Number.isFinite(player.duration) ? player.duration : 0;
      $("#playerSeek").max = String(duration || 0);
      $("#playerSeek").disabled = !duration;
      $("#playerDuration").textContent = fmtMedia(duration);
    });
    player.addEventListener("error", () => {
      setPlaying(false);
      toast("warn", "无法播放", "这个文件暂时不能解码，或文件已经不在原来的位置。");
    });
    $("#btnPlaylistDir").addEventListener("click", choosePlaylistDir);
    $("#btnPlaylistImport").addEventListener("click", importPlaylistFolder);
    $("#btnPlaylistExport").addEventListener("click", () => exportPlaylists(false));
    $("#btnPlaylistExportCopy").addEventListener("click", () => exportPlaylists(true));
    $("#btnGroupCreate").addEventListener("click", createGroup);
    $("#btnPlaylistCreate").addEventListener("click", createPlaylist);
    $("#btnPlaylistPlay").addEventListener("click", playSelected);
    $("#btnDailyPlay").addEventListener("click", playDaily);
    $("#btnDailySave").addEventListener("click", saveDaily);
    $("#playlistTree").addEventListener("click", onPlaylistClick);
    $("#playlistTracks").addEventListener("click", onPlaylistTrackClick);
    $("#btnOrganizeCopy").addEventListener("click", () => setOrganizeMode("copy"));
    $("#btnOrganizeMove").addEventListener("click", () => setOrganizeMode("move"));
    $("#btnOrganizeApply").addEventListener("click", applyOrganize);
    $("#btnOrganizeCancel").addEventListener("click", () => { $("#organizeDialog").hidden = true; });
    $("#btnDoneClose").addEventListener("click", () => { $("#doneDialog").hidden = true; });
    $("#btnDoneLibrary").addEventListener("click", () => { $("#doneDialog").hidden = true; window.musicLibrary.openPage("library"); });
    $("#btnDoneOrganize").addEventListener("click", () => { $("#doneDialog").hidden = true; openOrganize(lib.organizePaths); });
    $("#btnPosterClose").addEventListener("click", () => { $("#posterDialog").hidden = true; });
    $("#btnPosterSave").addEventListener("click", savePoster);
    $("#nameDialogOk").addEventListener("click", () => closeName($("#nameDialogInput").value.trim()));
    $("#nameDialogCancel").addEventListener("click", () => closeName(""));
    $("#nameDialogInput").addEventListener("keydown", (event) => {
      if (event.key === "Enter") closeName($("#nameDialogInput").value.trim());
    });
    document.addEventListener("keydown", (event) => {
      if (event.key === "Escape") {
        if (!$("#posterDialog").hidden) $("#posterDialog").hidden = true;
        else if (!$("#organizeDialog").hidden) $("#organizeDialog").hidden = true;
        else if (!$("#doneDialog").hidden) $("#doneDialog").hidden = true;
        else if (!$("#nameDialog").hidden) closeName("");
        return;
      }
      if (event.key !== " " || event.repeat) return;
      const tag = event.target && event.target.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || tag === "BUTTON") return;
      if (!lib.playback || !lib.playback.track) return;
      event.preventDefault();
      togglePlay();
    });
    $("#btnSetLibrary").addEventListener("click", async () => {
      const path = await rt.OpenDirectoryDialog({ Title: "选择曲库目录", CanCreateDirectories: true });
      if (path) $("#setLibrary").value = path;
    });
    $("#btnSetPlaylist").addEventListener("click", async () => {
      const path = await rt.OpenDirectoryDialog({ Title: "选择歌单目录", CanCreateDirectories: true });
      if (path) $("#setPlaylist").value = path;
    });
  }

  async function refresh(force) {
    if (!force && Date.now() - (lib.refreshedAt || 0) < 1500) return;
    lib.refreshedAt = Date.now();
    try {
      applyView(await app.RefreshLibrary(), "");
    } catch (error) {
      toast("bad", "曲库读取失败", errorText(error));
    }
  }

  function applyView(view, reason) {
    if (!view) return;
    const previous = lib.seenCount;
    lib.tracks = Array.isArray(view.tracks) ? view.tracks : [];
    lib.byId = new Map(lib.tracks.map((track) => [track.id, track]));
    lib.roots = view.roots || [];
    lib.libraryDir = view.libraryDir || "";
    lib.outputDir = view.outputDir || "";
    lib.playlistDir = view.playlistDir || "";
    lib.organizePrompt = !!view.organizePrompt;
    lib.notice = view.notice || "";
    lib.seenCount = lib.tracks.length;
    const count = $("#libraryCount");
    if (count) {
      count.textContent = String(lib.tracks.length);
      count.hidden = !lib.tracks.length;
    }
    const badge = $("#libraryCountBadge");
    if (badge) badge.textContent = String(lib.tracks.length);
    const roots = $("#libraryRoots");
    if (roots) roots.textContent = rootsText();
    renderTracks();
    if (reason === "decrypt" && lib.tracks.length > previous) {
      toast("ok", "曲库已更新", `新增 ${lib.tracks.length - previous} 首，可以在曲库里播放。`);
    }
    const current = lib.playback && lib.playback.track;
    if (current && !lib.byId.has(current.id)) {
      const still = audio();
      if (still && !still.paused && still.src) return;
    }
  }

  function rootsText() {
    if (lib.notice && !lib.roots.length) return lib.notice;
    if (!lib.roots.length && !lib.libraryDir && !lib.outputDir) return "还没有曲库目录。可以选择文件夹，或先在工作台把歌曲解密到输出目录。";
    if (!lib.roots.length) return lib.notice || "这些目录里还没有可播放的音频。";
    return (lib.notice ? `${lib.notice} · ` : "") + "正在查看 " + lib.roots.join("、");
  }

  function visibleTracks() {
    const query = lib.query.toLocaleLowerCase();
    const items = lib.tracks.filter((track) => {
      if (!query) return true;
      return `${track.title} ${track.artist} ${track.album} ${track.name}`.toLocaleLowerCase().includes(query);
    });
    const key = lib.sort || "title";
    items.sort((a, b) => String(a[key] || a.title || "").localeCompare(String(b[key] || b.title || ""), "zh-CN"));
    return items;
  }

  function renderTracks() {
    const list = $("#libraryList");
    if (!list) return;
    const items = visibleTracks();
    if (!items.length) {
      list.innerHTML = `<div class="empty-state"><div class="empty-icon"><svg class="icon"><use href="#i-music"/></svg></div><strong>${lib.tracks.length ? "没有匹配的歌曲" : "曲库是空的"}</strong><p>${lib.tracks.length ? "换一个关键词试试" : "选择文件夹，或先解密歌曲。完成后会自动出现在这里。"}</p></div>`;
      return;
    }
    const current = lib.playback && lib.playback.track && lib.playback.track.id;
    list.innerHTML = items.map((track) => {
      const cover = track.hasCover
        ? `<img class="track-cover" alt="" src="/media/cover/${encodeURIComponent(track.id)}?v=${track.modTime || 0}">`
        : `<span class="track-cover placeholder"><svg class="icon"><use href="#i-music"/></svg></span>`;
      const meta = [track.artist, track.album].filter(Boolean).join(" · ") || "无标签信息";
      return `<button class="track-row${track.id === current ? " is-current" : ""}" type="button" data-track-id="${esc(track.id)}" title="${esc(track.path)}">${cover}<span class="track-copy"><strong>${esc(track.title || track.name)}</strong><span>${esc(meta)}</span></span><em class="track-format">${esc(track.format || "")}</em>${track.hasLyrics ? `<i class="track-lyric">词</i>` : ""}</button>`;
    }).join("");
  }

  async function onTrackClick(event) {
    const row = event.target.closest("[data-track-id]");
    if (!row) return;
    const id = row.dataset.trackId;
    const player = audio();
    if (lib.playback && lib.playback.track && lib.playback.track.id === id && player.src) {
      togglePlay();
      return;
    }
    const order = visibleTracks().map((track) => track.id);
    try {
      const playback = await app.PlayTrack(id, order);
      await startPlayback(playback, false);
    } catch (error) {
      toast("bad", "无法播放", errorText(error));
    }
  }

  async function startPlayback(playback, keepAudio) {
    if (!playback || !playback.track) return;
    const same = lib.playback && lib.playback.track && lib.playback.track.id === playback.track.id && lib.playback.track.modTime === playback.track.modTime;
    lib.playback = playback;
    lib.lyrics = playback.lyrics || { lines: [], synced: false, source: "" };
    lib.recordedFor = "";
    paintPlayer();
    renderLyrics(playerTimeMs());
    renderTracks();
    if (keepAudio && same) return;
    const token = ++lib.generation;
    const player = audio();
    player.src = `/media/audio/${encodeURIComponent(playback.track.id)}?v=${playback.track.modTime || 0}`;
    try {
      await player.play();
    } catch (error) {
      if (token === lib.generation) toast("warn", "无法播放", errorText(error));
    }
    if (playback.track.hasCover) {
      try { applyTint(await app.CoverPalette(playback.track.id)); } catch { applyTint([]); }
    } else applyTint([]);
    if (lib.lyrics.lines && lib.lyrics.lines.length && !lib.dismissed) setLyricsOpen(true, false);
  }

  function paintPlayer() {
    const track = lib.playback && lib.playback.track;
    $("#btnPlay").disabled = !track;
    $("#btnPrev").disabled = !track;
    $("#btnNext").disabled = !(lib.playback && lib.playback.hasNext);
    $("#btnPoster").disabled = !track;
    $("#btnAddPlaylist").disabled = !track;
    if (!track) {
      $("#playerTitle").textContent = "未在播放";
      $("#playerArtist").textContent = "在曲库中选择一首歌曲";
      $("#playerCover").innerHTML = `<svg class="icon"><use href="#i-music"/></svg>`;
      $("#playerQueue").hidden = true;
      return;
    }
    $("#playerTitle").textContent = track.title || track.name;
    const meta = [track.artist, track.album].filter(Boolean).join(" · ") || "无标签信息";
    $("#playerArtist").textContent = meta;
    $("#playerCover").innerHTML = track.hasCover
      ? `<img alt="" src="/media/cover/${encodeURIComponent(track.id)}?v=${track.modTime || 0}">`
      : `<svg class="icon"><use href="#i-music"/></svg>`;
    const queue = $("#playerQueue");
    if (lib.playback.count > 1) {
      queue.hidden = false;
      queue.textContent = `${lib.playback.index + 1} / ${lib.playback.count}`;
    } else queue.hidden = true;
    $("#btnLyrics").classList.toggle("has-lyrics", !!(track.hasLyrics || (lib.lyrics.lines || []).length));
  }

  function setPlaying(playing) {
    const icon = $("#playIcon");
    if (icon) icon.setAttribute("href", playing ? "#i-pause" : "#i-play");
    $("#btnPlay").setAttribute("aria-label", playing ? "暂停" : "播放");
  }

  function togglePlay() {
    const player = audio();
    if (!lib.playback || !lib.playback.track) return;
    if (player.paused) player.play().catch((error) => toast("warn", "无法播放", errorText(error)));
    else player.pause();
  }

  async function next() {
    const playback = await app.PlayerNext();
    if (playback && playback.changed) await startPlayback(playback, false);
  }

  async function previous() {
    const player = audio();
    if (player.currentTime > 3) {
      player.currentTime = 0;
      return;
    }
    const playback = await app.PlayerPrevious();
    if (playback && playback.changed) await startPlayback(playback, false);
    else player.currentTime = 0;
  }

  async function onEnded() {
    const before = lib.playback && lib.playback.track && lib.playback.track.id;
    const playback = await app.PlayerNext();
    if (playback && playback.changed && playback.track && playback.track.id !== before) await startPlayback(playback, false);
    else setPlaying(false);
  }

  function onTime() {
    const player = audio();
    if (!lib.seeking && Number.isFinite(player.currentTime)) {
      $("#playerSeek").value = String(player.currentTime);
      $("#playerTime").textContent = fmtMedia(player.currentTime);
    }
    renderLyrics(playerTimeMs());
    const track = lib.playback && lib.playback.track;
    if (track && player.currentTime > 12 && lib.recordedFor !== track.id) {
      lib.recordedFor = track.id;
      app.RecordPlay(track.path);
    }
    if (!player.paused) startViz();
  }

  function playerTimeMs() {
    const player = audio();
    return Number.isFinite(player.currentTime) ? player.currentTime * 1000 : 0;
  }

  function renderLyrics(positionMs) {
    const lines = (lib.lyrics && lib.lyrics.lines) || [];
    const source = { lrc: "同名歌词文件", embedded: "内嵌歌词" }[lib.lyrics && lib.lyrics.source] || "";
    $("#lyricsSource").textContent = source;
    const active = lib.lyrics && lib.lyrics.synced && window.LyricLines ? window.LyricLines.activeLyricIndex(lines, positionMs) : -1;
    const html = lines.length
      ? lines.map((line, index) => `<div class="lyric-line${index === active ? " active" : ""}" data-lyric-index="${index}">${esc(line.text || " ")}</div>`).join("")
      : `<div class="lyrics-empty">${lib.playback && lib.playback.track ? "这首歌曲没有歌词" : "播放后，歌词会显示在这里"}</div>`;
    const drawer = $("#drawerLyrics");
    if (drawer.innerHTML !== html) drawer.innerHTML = html;
    if (active !== lib.activeLyric) {
      lib.activeLyric = active;
      const node = drawer.querySelector(`[data-lyric-index="${active}"]`);
      if (node && lib.lyricsOpen) {
        const delta = node.getBoundingClientRect().top - drawer.getBoundingClientRect().top;
        drawer.scrollTop += delta - drawer.clientHeight / 2 + node.clientHeight / 2;
      }
    }
  }

  function setLyricsOpen(open, fromUser) {
    lib.lyricsOpen = open;
    if (fromUser) lib.dismissed = !open;
    $("#lyricsDrawer").hidden = !open;
    $("#btnLyrics").setAttribute("aria-pressed", open ? "true" : "false");
    $("#btnLyrics").classList.toggle("is-on", open);
  }

  function applyTint(colors) {
    const root = document.documentElement;
    if (!colors || !colors.length) root.style.removeProperty("--cover-tint");
    else root.style.setProperty("--cover-tint", colors[0]);
  }

  function toggleViz() {
    lib.viz = !lib.viz;
    localStorage.setItem(VIZ_KEY, lib.viz ? "1" : "0");
    $("#btnViz").classList.toggle("is-on", lib.viz);
    $("#btnViz").setAttribute("aria-pressed", lib.viz ? "true" : "false");
    if (!lib.viz) stopViz(true);
    else startViz();
  }

  function ensureGraph() {
    if (lib.graphOK) return true;
    if (lib.graphFailed) return false;
    const Ctx = window.AudioContext || window.webkitAudioContext;
    if (!Ctx) return false;
    try {
      const player = audio();
      lib.audioCtx = new Ctx();
      const source = lib.audioCtx.createMediaElementSource(player);
      lib.analyser = lib.audioCtx.createAnalyser();
      lib.analyser.fftSize = 64;
      source.connect(lib.analyser);
      lib.analyser.connect(lib.audioCtx.destination);
      lib.freq = new Uint8Array(lib.analyser.frequencyBinCount);
      lib.graphOK = true;
      return true;
    } catch (error) {
      lib.graphFailed = true;
      lib.viz = false;
      $("#btnViz").classList.remove("is-on");
      toast("warn", "律动不可用", errorText(error));
      return false;
    }
  }

  function startViz() {
    if (!lib.viz || audio().paused) return;
    if (!ensureGraph()) return;
    if (lib.audioCtx.state === "suspended") lib.audioCtx.resume();
    if (lib.raf) return;
    const canvas = $("#vizCanvas");
    const ctx = canvas.getContext("2d");
    const draw = () => {
      lib.raf = 0;
      if (!lib.viz || audio().paused) return;
      lib.analyser.getByteFrequencyData(lib.freq);
      const width = canvas.width;
      const height = canvas.height;
      ctx.clearRect(0, 0, width, height);
      const tint = getComputedStyle(document.documentElement).getPropertyValue("--cover-tint").trim() || getComputedStyle(document.documentElement).getPropertyValue("--accent").trim();
      ctx.fillStyle = tint || "#b8d878";
      const bars = 16;
      const gap = 2;
      const barWidth = (width - gap * (bars - 1)) / bars;
      for (let i = 0; i < bars; i++) {
        const value = lib.freq[i] / 255;
        const barHeight = Math.max(2, value * height);
        ctx.globalAlpha = 0.45 + value * 0.55;
        ctx.fillRect(i * (barWidth + gap), height - barHeight, barWidth, barHeight);
      }
      ctx.globalAlpha = 1;
      lib.raf = requestAnimationFrame(draw);
    };
    lib.raf = requestAnimationFrame(draw);
  }

  function stopViz(clear) {
    if (lib.raf) cancelAnimationFrame(lib.raf);
    lib.raf = 0;
    if (clear) {
      const canvas = $("#vizCanvas");
      canvas.getContext("2d").clearRect(0, 0, canvas.width, canvas.height);
    }
  }

  async function chooseLibraryDir() {
    const path = await rt.OpenDirectoryDialog({ Title: "选择曲库目录", CanCreateDirectories: true });
    if (!path) return;
    applyView(await app.SetLibraryDir(path), "");
    const input = $("#setLibrary");
    if (input) input.value = path;
    toast("ok", "曲库目录已更新", path);
  }

  function openLibraryDir() {
    const target = lib.libraryDir || lib.outputDir || (lib.roots && lib.roots[0]) || "";
    if (!target) return toast("warn", "还没有目录", "先选择曲库目录或输出目录。");
    app.OpenDirectory(target);
  }

  async function openOrganize(paths) {
    const clean = (paths || []).filter(Boolean);
    if (!clean.length) return toast("warn", "没有可整理的歌曲", "先解密或在曲库里选择歌曲。");
    let root = lib.libraryDir || normalizeUserPath(($("#setLibrary") && $("#setLibrary").value) || "");
    if (!root) {
      root = await rt.OpenDirectoryDialog({ Title: "选择整理后的曲库目录", CanCreateDirectories: true });
      if (!root) return;
      applyView(await app.SetLibraryDir(root), "");
    }
    lib.organizePaths = clean;
    lib.organizeMode = "copy";
    setOrganizeMode("copy");
    $("#organizeFill").checked = true;
    try {
      const plan = await app.PlanOrganize(clean, root, "copy", true);
      lib.plan = plan;
      renderPlan(plan);
      $("#organizeDialog").hidden = false;
    } catch (error) {
      toast("bad", "无法预览整理", errorText(error));
    }
  }

  function setOrganizeMode(mode) {
    lib.organizeMode = mode === "move" ? "move" : "copy";
    $("#btnOrganizeCopy").classList.toggle("primary", lib.organizeMode === "copy");
    $("#btnOrganizeCopy").classList.toggle("secondary", lib.organizeMode !== "copy");
    $("#btnOrganizeMove").classList.toggle("primary", lib.organizeMode === "move");
    $("#btnOrganizeMove").classList.toggle("secondary", lib.organizeMode !== "move");
  }

  function renderPlan(plan) {
    const items = plan.items || [];
    const ready = items.filter((item) => item.action !== "skip").length;
    $("#organizeSummary").textContent = `将整理 ${ready} 首到 ${plan.root || "曲库目录"}。复制会保留原文件，移动则会从原位置拿走。已有标签不会被改写。`;
    const labels = { title: "标题", artist: "艺术家", album: "专辑", cover: "封面" };
    $("#organizeList").innerHTML = items.slice(0, 80).map((item) => {
      const fill = (item.fill || []).map((key) => labels[key] || key).join("、");
      return `<div class="organize-row"><strong>${esc(item.title || fileBase(item.src))}</strong><span>${esc(item.artist || "未分类")} / ${esc(item.album || "未分类专辑")}</span><em>${esc(fill ? "补全 " + fill : (item.reason || item.action))}</em></div>`;
    }).join("") || `<div class="lyrics-empty">没有需要移动的文件</div>`;
    if (items.length > 80) $("#organizeList").insertAdjacentHTML("beforeend", `<div class="lyrics-empty">还有 ${items.length - 80} 首，确认时会一并处理</div>`);
  }

  async function applyOrganize() {
    $("#btnOrganizeApply").disabled = true;
    try {
      const playing = lib.playback && lib.playback.track;
      const result = await app.ApplyOrganize(lib.organizePaths, lib.libraryDir, lib.organizeMode, $("#organizeFill").checked);
      $("#organizeDialog").hidden = true;
      toast("ok", "整理完成", `复制 ${result.copied || 0} · 移动 ${result.moved || 0} · 补全 ${result.filled || 0} · 跳过 ${result.skipped || 0}`);
      const moved = (result.items || []).find((item) => item.action === "move" && playing && pathKey(item.src) === pathKey(playing.path));
      await refresh(true);
      if (moved && moved.dest) {
        try { await startPlayback(await app.PlayPaths([moved.dest], 0), false); } catch { /* 原文件已经移走，下一首由用户决定 */ }
      }
    } catch (error) {
      toast("bad", "整理失败", errorText(error));
    } finally {
      $("#btnOrganizeApply").disabled = false;
    }
  }

  function onDecryptFinished(summary, items) {
    if (!summary || summary.cancelled) return;
    const reason = summary.stopReason || summary.reason;
    if (reason === "timeout" || reason === "injector" || reason === "fatal") return;
    const paths = (items || []).filter((item) => item.status === "success" && item.outPath).map((item) => item.outPath);
    lib.organizePaths = paths;
    $("#doneTitle").textContent = summary.failed ? "解密完成，有失败项" : "解密完成";
    $("#doneSuccess").textContent = String(summary.success || 0);
    $("#doneFailed").textContent = String(summary.failed || 0);
    $("#doneSkipped").textContent = String(summary.skipped || 0);
    $("#doneDuration").textContent = "正在读取时长和封面…";
    $("#doneFormats").textContent = "";
    $("#doneCovers").innerHTML = "";
    $("#btnDoneOrganize").hidden = !paths.length;
    $("#btnDoneOrganize").textContent = lib.organizePrompt ? "预览整理" : "整理到曲库";
    $("#doneDialog").hidden = false;
    fillDigest(paths);
  }

  async function fillDigest(paths) {
    if (!paths.length) {
      $("#doneDuration").textContent = "这次没有新的音频文件。";
      return;
    }
    try {
      const digest = await app.DigestOutputs(paths);
      const seconds = Number(digest.duration) || 0;
      $("#doneDuration").textContent = digest.knownDuration
        ? `可识别时长合计 ${fmtClock(seconds)}，其中 ${digest.knownDuration} 首读到了时长。`
        : "这些文件没有读到时长信息。";
      const formats = (digest.formats || []).map((item) => `${item.name} × ${item.count}${item.quality ? " · " + item.quality : ""}`);
      $("#doneFormats").textContent = formats.join("    ");
      $("#doneCovers").innerHTML = (digest.covers || []).map((src) => `<img alt="" src="${esc(src)}">`).join("");
    } catch (error) {
      $("#doneDuration").textContent = "时长和封面暂时没有读到。";
    }
  }

  function openPoster() {
    const track = lib.playback && lib.playback.track;
    if (!track) return;
    const lines = window.LyricLines ? window.LyricLines.posterLines(lib.lyrics.lines || [], playerTimeMs(), 8) : [];
    const canvas = $("#posterCanvas");
    const ctx = canvas.getContext("2d");
    const dark = document.documentElement.dataset.theme !== "light";
    const paint = (image) => {
      ctx.fillStyle = dark ? "#141612" : "#f4f5f0";
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      ctx.fillStyle = dark ? "#1e211c" : "#ffffff";
      roundRect(ctx, 48, 48, canvas.width - 96, canvas.height - 96, 28);
      ctx.fill();
      const coverSize = 520;
      const x = (canvas.width - coverSize) / 2;
      ctx.save();
      roundRect(ctx, x, 96, coverSize, coverSize, 24);
      ctx.clip();
      if (image) ctx.drawImage(image, x, 96, coverSize, coverSize);
      else {
        ctx.fillStyle = dark ? "#2a2e26" : "#e7eadf";
        ctx.fillRect(x, 96, coverSize, coverSize);
      }
      ctx.restore();
      ctx.fillStyle = dark ? "#edf0e8" : "#252a22";
      ctx.font = "600 42px 'Segoe UI', 'Microsoft YaHei', sans-serif";
      ctx.fillText(trimText(ctx, track.title || track.name, canvas.width - 140), 72, 690);
      ctx.fillStyle = dark ? "#a1a89a" : "#60695b";
      ctx.font = "28px 'Segoe UI', 'Microsoft YaHei', sans-serif";
      ctx.fillText(trimText(ctx, [track.artist, track.album].filter(Boolean).join(" · ") || "无标签信息", canvas.width - 140), 72, 738);
      ctx.fillStyle = dark ? "#edf0e8" : "#252a22";
      ctx.font = "26px 'Segoe UI', 'Microsoft YaHei', sans-serif";
      const excerpt = lines.length ? lines : ["这首歌曲没有歌词"];
      excerpt.forEach((line, index) => ctx.fillText(trimText(ctx, line, canvas.width - 150), 72, 820 + index * 42));
      ctx.fillStyle = dark ? "#737b6c" : "#879080";
      ctx.font = "18px 'Segoe UI', 'Microsoft YaHei', sans-serif";
      ctx.fillText("Music Decryptor · 本地歌词", 72, canvas.height - 78);
      $("#posterDialog").hidden = false;
    };
    if (!track.hasCover) return paint(null);
    const image = new Image();
    image.onload = () => paint(image);
    image.onerror = () => paint(null);
    image.src = `/media/cover/${encodeURIComponent(track.id)}?v=${track.modTime || 0}`;
  }

  function roundRect(ctx, x, y, w, h, r) {
    ctx.beginPath();
    ctx.moveTo(x + r, y);
    ctx.arcTo(x + w, y, x + w, y + h, r);
    ctx.arcTo(x + w, y + h, x, y + h, r);
    ctx.arcTo(x, y + h, x, y, r);
    ctx.arcTo(x, y, x + w, y, r);
    ctx.closePath();
  }

  function trimText(ctx, text, width) {
    const value = String(text || "");
    if (ctx.measureText(value).width <= width) return value;
    let out = value;
    while (out && ctx.measureText(out + "…").width > width) out = out.slice(0, -1);
    return out + "…";
  }

  async function savePoster() {
    const canvas = $("#posterCanvas");
    const blob = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
    if (!blob) return toast("bad", "海报生成失败", "");
    const bytes = new Uint8Array(await blob.arrayBuffer());
    let binary = "";
    for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    const title = (lib.playback && lib.playback.track && lib.playback.track.title) || "歌词海报";
    try {
      const path = await app.SavePoster(`${title}.png`, btoa(binary));
      if (path) toast("ok", "海报已保存", path);
    } catch (error) {
      toast("bad", "海报保存失败", errorText(error));
    }
  }

  async function loadPlaylists() {
    try {
      if (!lib.tracks.length) await refresh(true);
      lib.tree = await app.PlaylistTree();
      lib.daily = await app.DailyMix();
      renderPlaylists();
    } catch (error) {
      toast("bad", "歌单读取失败", errorText(error));
    }
  }

  function renderPlaylists() {
    const tree = lib.tree || { groups: [], notice: "" };
    $("#playlistNotice").textContent = tree.notice || (tree.root ? `歌单目录 ${tree.root}` : "");
    $("#playlistTree").innerHTML = renderGroups(tree.groups || [], 0) || `<div class="lyrics-empty">还没有歌单。导入文件夹，或新建一个分组。</div>`;
    const daily = $("#dailyList");
    daily.innerHTML = (lib.daily || []).slice(0, 8).map((track) => `<span>${esc(track.title || track.name)}</span>`).join("") || `<span>曲库里还没有足够的歌曲</span>`;
    renderSelected();
  }

  function renderGroups(groups, depth) {
    return (groups || []).map((group) => {
      const lists = (group.playlists || []).map((list) => `<button class="playlist-item${selectedIs(group.path, list.name) ? " is-current" : ""}" type="button" data-group="${esc(group.path || "")}" data-name="${esc(list.name)}"><span>${esc(list.name)}</span><em>${(list.tracks || []).length}</em></button>`).join("");
      return `<div class="playlist-group" style="--depth:${depth}"><div class="playlist-group-name">${esc(group.name || "未分组")}</div>${lists}${renderGroups(group.children || [], depth + 1)}</div>`;
    }).join("");
  }

  function selectedIs(group, name) {
    return lib.selected && lib.selected.group === group && lib.selected.name === name;
  }

  function findPlaylist(group, name, groups) {
    for (const item of groups || []) {
      if ((item.path || "") === group) {
        const found = (item.playlists || []).find((list) => list.name === name);
        if (found) return found;
      }
      const nested = findPlaylist(group, name, item.children || []);
      if (nested) return nested;
    }
    return null;
  }

  function onPlaylistClick(event) {
    const button = event.target.closest("[data-name]");
    if (!button) return;
    lib.selected = { group: button.dataset.group || "", name: button.dataset.name };
    renderPlaylists();
  }

  function renderSelected() {
    const host = $("#playlistTracks");
    if (!lib.selected) {
      host.innerHTML = `<div class="lyrics-empty">选择左侧的歌单</div>`;
      return;
    }
    const list = findPlaylist(lib.selected.group, lib.selected.name, (lib.tree && lib.tree.groups) || []);
    if (!list) {
      host.innerHTML = `<div class="lyrics-empty">这张歌单已经不在文件夹里</div>`;
      return;
    }
    $("#playlistHeading").textContent = list.name;
    if (!(list.tracks || []).length) {
      host.innerHTML = `<div class="lyrics-empty">歌单是空的。播放歌曲后可以加入这里。</div>`;
      return;
    }
    host.innerHTML = list.tracks.map((track, index) => `<div class="playlist-track${track.missing ? " is-missing" : ""}"><button type="button" data-play-index="${index}"><strong>${esc(track.title || fileBase(track.path))}</strong><span>${esc(track.artist || track.path)}</span></button><span class="playlist-track-actions"><button type="button" data-move="-1" data-index="${index}" title="上移">↑</button><button type="button" data-move="1" data-index="${index}" title="下移">↓</button><button type="button" data-remove="${index}" title="移除">×</button></span></div>`).join("");
  }

  async function onPlaylistTrackClick(event) {
    const play = event.target.closest("[data-play-index]");
    const move = event.target.closest("[data-move]");
    const remove = event.target.closest("[data-remove]");
    if (!lib.selected) return;
    try {
      if (play) {
        const list = findPlaylist(lib.selected.group, lib.selected.name, lib.tree.groups || []);
        const start = window.PlayableList ? window.PlayableList.playableIndex(list.tracks || [], Number(play.dataset.playIndex)) : Number(play.dataset.playIndex);
        if (start < 0) return toast("warn", "这个文件已经不在原来的位置", "");
        const paths = (list.tracks || []).filter((track) => !track.missing).map((track) => track.path);
        const playback = await app.PlayPaths(paths, start);
        await startPlayback(playback, false);
      } else if (move) {
        const from = Number(move.dataset.index);
        const to = from + Number(move.dataset.move);
        lib.tree = await app.ReorderPlaylistTracks(lib.selected.group, lib.selected.name, from, to);
        renderPlaylists();
      } else if (remove) {
        lib.tree = await app.RemovePlaylistTrack(lib.selected.group, lib.selected.name, Number(remove.dataset.remove));
        renderPlaylists();
      }
    } catch (error) {
      toast("bad", "歌单操作失败", errorText(error));
    }
  }

  async function playSelected() {
    if (!lib.selected) return toast("warn", "先选择歌单", "");
    const list = findPlaylist(lib.selected.group, lib.selected.name, (lib.tree && lib.tree.groups) || []);
    const paths = ((list && list.tracks) || []).filter((track) => !track.missing).map((track) => track.path);
    if (!paths.length) return toast("warn", "这张歌单没有可播放的文件", "");
    try {
      await startPlayback(await app.PlayPaths(paths, 0), false);
    } catch (error) {
      toast("bad", "无法播放", errorText(error));
    }
  }

  async function playDaily() {
    const paths = (lib.daily || []).map((track) => track.path);
    if (!paths.length) return toast("warn", "今天还没有可推荐的歌曲", "先让曲库里有一些音频。");
    try { await startPlayback(await app.PlayPaths(paths, 0), false); }
    catch (error) { toast("bad", "无法播放", errorText(error)); }
  }

  async function saveDaily() {
    if (!lib.playlistDir) return toast("warn", "请先选择歌单目录", "");
    const name = await askName("保存每日推荐", "每日推荐");
    if (!name) return;
    try {
      lib.tree = await app.SaveDailyMix("", name);
      renderPlaylists();
      toast("ok", "已保存为歌单", name);
    } catch (error) {
      toast("bad", "保存失败", errorText(error));
    }
  }

  async function choosePlaylistDir() {
    const path = await rt.OpenDirectoryDialog({ Title: "选择歌单目录", CanCreateDirectories: true });
    if (!path) return;
    lib.tree = await app.SetPlaylistDir(path);
    lib.playlistDir = path;
    const input = $("#setPlaylist");
    if (input) input.value = path;
    renderPlaylists();
  }

  async function importPlaylistFolder() {
    if (!lib.playlistDir && !$("#setPlaylist").value) {
      await choosePlaylistDir();
      if (!lib.playlistDir && !(lib.tree && lib.tree.root)) return;
    }
    const path = await rt.OpenDirectoryDialog({ Title: "选择要导入的音乐或歌单文件夹", CanCreateDirectories: false });
    if (!path) return;
    await importDrop([path]);
  }

  async function importDrop(paths) {
    const dir = await app.ResolveDropPath(paths[0]);
    if (!dir) return toast("warn", "无法读取拖入内容", "");
    try {
      lib.tree = await app.ImportPlaylists(dir);
      renderPlaylists();
      toast("ok", "歌单已按文件夹导入", dir);
    } catch (error) {
      toast("bad", "导入失败", errorText(error));
    }
  }

  async function exportPlaylists(copyAudio) {
    try {
      const path = await app.ExportPlaylists(!!copyAudio);
      if (path) toast("ok", copyAudio ? "歌单和音频已导出" : "M3U 歌单已导出", path);
    } catch (error) {
      toast("bad", "导出失败", errorText(error));
    }
  }

  async function createGroup() {
    const name = await askName("新建分组", "");
    if (!name) return;
    try {
      lib.tree = await app.CreatePlaylistGroup("", name);
      renderPlaylists();
    } catch (error) {
      toast("bad", "无法创建分组", errorText(error));
    }
  }

  async function createPlaylist() {
    const name = await askName("新建歌单", "");
    if (!name) return;
    const group = lib.selected ? lib.selected.group : "";
    try {
      lib.tree = await app.CreatePlaylist(group, name);
      lib.selected = { group, name };
      renderPlaylists();
    } catch (error) {
      toast("bad", "无法创建歌单", errorText(error));
    }
  }

  async function addCurrentToPlaylist() {
    const track = lib.playback && lib.playback.track;
    if (!track) return;
    if (!lib.selected) return toast("warn", "先在歌单页选择一张歌单", "");
    try {
      lib.tree = await app.AddPlaylistTracks(lib.selected.group, lib.selected.name, [track.path]);
      if (lib.page === "playlists") renderPlaylists();
      toast("ok", "已加入歌单", lib.selected.name);
    } catch (error) {
      toast("bad", "无法加入歌单", errorText(error));
    }
  }

  function askName(title, value) {
    $("#nameDialogTitle").textContent = title;
    $("#nameDialogInput").value = value || "";
    $("#nameDialog").hidden = false;
    $("#nameDialogInput").focus();
    return new Promise((resolve) => { lib.nameWait = resolve; });
  }

  function closeName(value) {
    $("#nameDialog").hidden = true;
    const resolve = lib.nameWait;
    lib.nameWait = null;
    if (resolve) resolve(value || "");
  }

  function onPage(page) {
    lib.page = page;
    if (page === "library") refresh(false);
    if (page === "playlists") loadPlaylists();
  }

  function wantsDrop() { return lib.page === "playlists"; }

  function onSettingsSaved() {
    const libraryDir = normalizeUserPath($("#setLibrary").value || "");
    const playlistDir = normalizeUserPath($("#setPlaylist").value || "");
    lib.organizePrompt = $("#setOrganizePrompt").checked;
    if (libraryDir !== lib.libraryDir || playlistDir !== lib.playlistDir) refresh(true);
    lib.playlistDir = playlistDir;
  }

  function openPage(page) {
    const button = document.querySelector(`.nav-item[data-page="${page}"]`);
    if (button) button.click();
  }

  function fmtMedia(seconds) {
    const total = Math.max(0, Math.floor(Number(seconds) || 0));
    const minutes = Math.floor(total / 60);
    return `${minutes}:${String(total % 60).padStart(2, "0")}`;
  }

  function fmtClock(seconds) {
    const total = Math.max(0, Math.round(Number(seconds) || 0));
    const minutes = Math.floor(total / 60);
    if (minutes < 60) return `${minutes} 分 ${total % 60} 秒`;
    return `${Math.floor(minutes / 60)} 小时 ${minutes % 60} 分`;
  }

  function fileBase(path) {
    const value = String(path || "");
    const index = Math.max(value.lastIndexOf("\\"), value.lastIndexOf("/"));
    return index >= 0 ? value.slice(index + 1) : value;
  }

  window.musicLibrary = { start, onPage, wantsDrop, importDrop, onSettingsSaved, onDecryptFinished, openPage };
})();
