"use strict";

const app = document.getElementById("app");
const picker = document.getElementById("picker");
const state = { types: [], marks: new Map(), problem: null, locked: false };

const TYPE_LABEL = {
  "off-by-one": "off-by-one (경계 오류)",
  "logic": "logic (논리 오류)",
  "error-handling": "error-handling (에러 처리)",
  "nil-check": "nil-check (nil 검사)",
  "concurrency": "concurrency (동시성)",
  "security": "security (보안)",
  "resource": "resource (자원 해제)"
};

const OUTCOME_LABEL = { hit: "적중", location: "위치만 적중", missed: "놓침" };

function el(tag, props, ...children) {
  const node = document.createElement(tag);
  if (props) {
    for (const [k, v] of Object.entries(props)) {
      if (v === undefined || v === null || v === false) continue;
      if (k === "class") node.className = v;
      else if (k === "text") node.textContent = String(v);
      else if (k.startsWith("on")) node.addEventListener(k.slice(2), v);
      else node.setAttribute(k, String(v));
    }
  }
  for (const c of children) {
    if (c === null || c === undefined || c === false) continue;
    node.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return node;
}

function clear(node) {
  while (node.firstChild) node.removeChild(node.firstChild);
}

async function api(path, opts) {
  const res = await fetch(path, Object.assign({ credentials: "same-origin" }, opts));
  let body = null;
  try { body = await res.json(); } catch (e) { body = null; }
  if (!res.ok) {
    const msg = body && body.error ? body.error : "HTTP " + res.status;
    throw new Error(msg);
  }
  return body;
}

function showError(err) {
  clear(app);
  app.append(el("p", { class: "error", text: "오류: " + err.message }));
}

function pct(v) {
  return (Math.round(v * 1000) / 10).toFixed(1) + "%";
}

function hidePicker() {
  picker.classList.add("hidden");
  clear(picker);
}

document.addEventListener("click", (ev) => {
  if (!picker.contains(ev.target) && !(ev.target.closest && ev.target.closest(".row"))) hidePicker();
});
document.addEventListener("keydown", (ev) => { if (ev.key === "Escape") hidePicker(); });

async function viewList() {
  const items = await api("/api/problems");
  clear(app);
  app.append(el("h1", { text: "문제 목록" }));
  if (items.length === 0) {
    app.append(el("p", { class: "muted", text: "문제가 없습니다. signoff gen 으로 생성하세요." }));
    return;
  }
  const tbody = el("tbody");
  for (const p of items) {
    tbody.append(el("tr", null,
      el("td", null, el("a", { href: "#/p/" + encodeURIComponent(p.id), text: p.id })),
      el("td", { text: p.title }),
      el("td", null, el("span", { class: "badge " + p.difficulty, text: p.difficulty })),
      el("td", { text: p.lines }),
      el("td", { text: p.attempts }),
      el("td", null, p.solved ? el("span", { class: "badge ac", text: "AC" }) : el("span", { class: "muted", text: "-" })),
      el("td", { text: p.attempts > 0 ? pct(p.best_score) : "-" })
    ));
  }
  app.append(el("table", null,
    el("thead", null, el("tr", null,
      el("th", { text: "ID" }), el("th", { text: "제목" }), el("th", { text: "난이도" }),
      el("th", { text: "줄 수" }), el("th", { text: "시도" }), el("th", { text: "AC" }), el("th", { text: "최고 점수" })
    )),
    tbody
  ));
}

function codeLines(code) {
  const lines = code.split("\n");
  if (lines.length > 0 && lines[lines.length - 1] === "") lines.pop();
  return lines;
}

function renderCode(container, code, result, defects) {
  clear(container);
  container.classList.toggle("locked", state.locked);
  const lines = codeLines(code);
  const rowClass = new Map();
  const rowTag = new Map();
  if (result) {
    const byId = new Map(defects.map((d) => [d.id, d]));
    for (const o of result.defects) {
      const d = byId.get(o.defect_id) || o;
      for (let l = d.line; l <= d.end_line; l++) {
        rowClass.set(l, "def-" + o.outcome);
        rowTag.set(l, d.type + " · " + OUTCOME_LABEL[o.outcome]);
      }
    }
    for (const fp of result.false_positives) {
      if (!rowClass.has(fp.line)) rowClass.set(fp.line, "fp");
      rowTag.set(fp.line, (rowTag.has(fp.line) ? rowTag.get(fp.line) + " / " : "") + "오탐: " + fp.type);
    }
  }
  lines.forEach((text, i) => {
    const n = i + 1;
    const mark = state.marks.get(n);
    let cls = "row";
    if (rowClass.has(n)) cls += " " + rowClass.get(n);
    else if (mark && !result) cls += " marked";
    const tag = result ? (rowTag.get(n) || "") : (mark ? mark : "");
    const row = el("div", { class: cls, "data-line": n },
      el("span", { class: "ln", text: n }),
      el("span", { class: "src", text: text.length ? text : " " }),
      el("span", { class: "tag", text: tag })
    );
    row.addEventListener("click", (ev) => {
      ev.stopPropagation();
      if (!state.locked) openPicker(row, n, container, code);
    });
    container.append(row);
  });
}

function openPicker(row, line, container, code) {
  clear(picker);
  picker.append(el("div", { class: "title", text: line + "번 줄 결함 유형" }));
  for (const t of state.types) {
    const current = state.marks.get(line) === t;
    picker.append(el("button", {
      text: (current ? "✓ " : "") + (TYPE_LABEL[t] || t),
      onclick: (ev) => {
        ev.stopPropagation();
        state.marks.set(line, t);
        hidePicker();
        renderCode(container, code, null, []);
        updateMarkCount();
      }
    }));
  }
  if (state.marks.has(line)) {
    picker.append(el("button", {
      text: "마크 삭제",
      onclick: (ev) => {
        ev.stopPropagation();
        state.marks.delete(line);
        hidePicker();
        renderCode(container, code, null, []);
        updateMarkCount();
      }
    }));
  }
  const rect = row.getBoundingClientRect();
  picker.classList.remove("hidden");
  const left = Math.min(rect.left + window.scrollX + 80, window.scrollX + document.documentElement.clientWidth - picker.offsetWidth - 8);
  picker.style.top = (rect.bottom + window.scrollY + 2) + "px";
  picker.style.left = Math.max(8, left) + "px";
}

function updateMarkCount() {
  const c = document.getElementById("mark-count");
  if (c) c.textContent = "표시한 결함: " + state.marks.size + "개";
}

async function viewProblem(id) {
  const p = await api("/api/problems/" + encodeURIComponent(id));
  state.problem = p;
  state.marks = new Map();
  state.locked = false;
  clear(app);
  const codeBox = el("div", { class: "code" });
  const resultBox = el("div");
  const approve = el("button", { class: "approve", text: "승인 (approve)" });
  const reject = el("button", { class: "reject", text: "거절 (reject)" });
  const submit = async (verdict) => {
    approve.disabled = true;
    reject.disabled = true;
    try {
      const marks = Array.from(state.marks.entries()).map(([line, type]) => ({ line, type }));
      const res = await api("/api/problems/" + encodeURIComponent(p.id) + "/submit", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ marks, verdict })
      });
      state.locked = true;
      hidePicker();
      renderCode(codeBox, p.code, res.result, res.defects);
      renderResult(resultBox, res);
      resultBox.scrollIntoView({ behavior: "smooth", block: "start" });
    } catch (err) {
      approve.disabled = false;
      reject.disabled = false;
      clear(resultBox);
      resultBox.append(el("p", { class: "error", text: "제출 실패: " + err.message }));
    }
  };
  approve.addEventListener("click", () => submit("approve"));
  reject.addEventListener("click", () => submit("reject"));
  app.append(
    el("h1", { text: p.title }),
    el("p", { class: "muted" },
      el("span", { class: "badge " + p.difficulty, text: p.difficulty }), " ",
      p.id + " · 시드 " + p.source_seed + " · 시도 " + p.attempts + (p.solved ? " · AC 기록 있음" : "")),
    el("div", { class: "layout" },
      el("div", { class: "panel" },
        el("h3", { text: "과제 설명" }),
        el("div", { class: "statement", text: p.statement }),
        el("h3", { text: "검수 방법" }),
        el("p", { class: "muted", text: "코드 줄을 클릭해 결함 유형을 표시하고, 승인 또는 거절을 선택하세요. 결함이 없다고 판단하면 표시 없이 승인합니다." })
      ),
      el("div", null,
        codeBox,
        el("div", { class: "actions" }, approve, reject, el("span", { id: "mark-count", class: "muted", text: "표시한 결함: 0개" }))
      )
    ),
    resultBox
  );
  renderCode(codeBox, p.code, null, []);
}

function renderResult(box, res) {
  clear(box);
  const r = res.result;
  const panel = el("div", { class: "panel" });
  panel.append(
    el("div", { class: "result-head" },
      el("span", { class: "badge " + (r.status === "AC" ? "ac" : "wa"), text: r.status }),
      el("span", { text: "점수 " + pct(r.score) }),
      el("span", { class: r.verdict_correct ? "" : "error", text: "판정 " + r.verdict + " (정답 " + r.expected_verdict + ")" }),
      el("span", { class: "muted", text: "적중 " + r.hit_points + " · 오탐 감점 " + r.penalty })
    ),
    el("div", { class: "legend" },
      el("span", { class: "l-hit", text: "적중(유형 일치)" }),
      el("span", { class: "l-location", text: "위치만 적중" }),
      el("span", { class: "l-missed", text: "놓침" }),
      el("span", { class: "l-fp", text: "오탐" })
    )
  );
  const outcomes = new Map(r.defects.map((o) => [o.defect_id, o]));
  if (res.defects.length === 0) {
    panel.append(el("p", { text: "이 문제는 결함이 없는 정상 코드입니다." }));
  }
  for (const d of res.defects) {
    const o = outcomes.get(d.id);
    const range = d.line === d.end_line ? d.line + "번 줄" : d.line + "–" + d.end_line + "번 줄";
    panel.append(el("div", { class: "defect" },
      el("h3", { text: d.id + " · " + d.type + " · " + range + " · " + (o ? OUTCOME_LABEL[o.outcome] : "") }),
      el("p", { text: d.description }),
      o && o.mark_line ? el("p", { class: "muted", text: "매칭된 표시: " + o.mark_line + "번 줄 (" + o.mark_type + ")" }) : null,
      el("div", { class: "diff" },
        el("div", null, el("div", { class: "muted", text: "원본" }), el("pre", { text: d.original || "(없음)" })),
        el("div", null, el("div", { class: "muted", text: "변경 후" }), el("pre", { text: d.mutated || "(삭제됨)" }))
      ),
      el("p", { class: "muted", text: "killed_by: " + (d.killed_by && d.killed_by.length ? d.killed_by.join(", ") : "-") })
    ));
  }
  if (r.false_positives.length) {
    panel.append(el("h3", { text: "오탐" }));
    const ul = el("ul");
    for (const fp of r.false_positives) ul.append(el("li", { text: fp.line + "번 줄 · " + fp.type }));
    panel.append(ul);
  }
  panel.append(
    el("h3", { text: "숨겨진 테스트" }),
    el("pre", { class: "tests", text: res.hidden_tests }),
    el("div", { class: "actions" },
      el("button", { text: "다시 풀기", onclick: () => route() }),
      el("a", { href: "#/", text: "목록으로" })
    )
  );
  box.append(panel);
}

async function viewStats() {
  const s = await api("/api/stats");
  clear(app);
  app.append(el("h1", { text: "통계" }));
  const kv = (k, v) => el("div", { class: "panel" }, el("div", { class: "muted", text: k }), el("div", { class: "v", text: v }));
  app.append(el("div", { class: "kv" },
    kv("제출", s.submissions),
    kv("AC율", pct(s.ac_rate)),
    kv("평균 점수", pct(s.avg_score)),
    kv("판정 정확도", pct(s.verdict_accuracy)),
    kv("오탐율", pct(s.fp_rate) + " (" + s.false_positives + "/" + s.marks + ")"),
    kv("해결한 문제", s.problems_solved + " / " + s.problems_total)
  ));
  app.append(el("h2", { text: "유형별 탐지율 (약점 프로필)" }));
  if (s.weakest) app.append(el("p", { class: "muted", text: "가장 약한 유형: " + (TYPE_LABEL[s.weakest] || s.weakest) }));
  const tbody = el("tbody");
  for (const t of s.types) {
    tbody.append(el("tr", null,
      el("td", { text: TYPE_LABEL[t.type] || t.type }),
      el("td", { text: t.total }),
      el("td", { text: t.located }),
      el("td", null, el("meter", { min: 0, max: 1, value: t.detect_rate }), " ", t.total ? pct(t.detect_rate) : "-"),
      el("td", { text: t.located ? pct(t.type_accuracy) : "-" })
    ));
  }
  app.append(el("table", null,
    el("thead", null, el("tr", null,
      el("th", { text: "유형" }), el("th", { text: "출제" }), el("th", { text: "위치 적중" }),
      el("th", { text: "탐지율" }), el("th", { text: "유형 정확도" })
    )),
    tbody
  ));
}

async function route() {
  hidePicker();
  const hash = location.hash || "#/";
  try {
    if (state.types.length === 0) {
      const t = await api("/api/types");
      state.types = t.types;
    }
    if (hash.startsWith("#/p/")) await viewProblem(decodeURIComponent(hash.slice(4)));
    else if (hash === "#/stats") await viewStats();
    else await viewList();
  } catch (err) {
    showError(err);
  }
}

window.addEventListener("hashchange", route);
route();
