// md_render.js — 极简 markdown 渲染（静态 message 用，不考虑消毒/流式）。
// 支持：代码块、行内代码、粗体、斜体、标题、列表、链接、换行。
// 用法：window.renderMd(text) → HTML 字符串。
// 注意：内容按可信处理（不消毒）；文本内容做 HTML 转义防注入。
(function () {
  function escapeHtml(s) {
    return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  }

  function renderMd(text) {
    if (!text) return "";
    // 1. 提取代码块（``` ... ```）和行内代码（`code`），用占位符保护（不被其他规则处理）。
    const codes = [];
    text = text.replace(/```([\s\S]*?)```/g, (m, code) => {
      codes.push(
        `<pre><code>${escapeHtml(code.replace(/^\n/, "").replace(/\n$/, ""))}</code></pre>`
      );
      return `\x00${codes.length - 1}\x00`;
    });
    text = text.replace(/`([^`\n]+)`/g, (m, code) => {
      codes.push(`<code>${escapeHtml(code)}</code>`);
      return `\x00${codes.length - 1}\x00`;
    });

    // 2. 转义 HTML（防文本内容注入）。
    let html = escapeHtml(text);

    // 3. 行内格式（链接、粗体、斜体）。
    html = html.replace(
      /\[([^\]]+)\]\(([^)\s]+)\)/g,
      '<a href="$2" target="_blank" rel="noopener">$1</a>'
    );
    html = html.replace(/\*\*([^*]+)\*\*/g, "<b>$1</b>");
    html = html.replace(/(^|[^*])\*([^*\n]+)\*/g, "$1<i>$2</i>");

    // 4. 逐行处理（标题、列表、表格、段落、代码块占位符）。
    const lines = html.split("\n");
    const out = [];
    let inUl = false,
      inOl = false;
      tableRows = [];
    const closeLists = () => {
      if (inUl) {
        out.push("</ul>");
        inUl = false;
      }
      if (inOl) {
        out.push("</ol>");
        inOl = false;
      }
    };
    const isSepRow = (cells) => cells.length > 0 && cells.every((c) => /^:?-+:?$/.test(c));
    const flushTable = () => {
      if (tableRows.length === 0) return;
      const headerIdx = tableRows.findIndex((r) => !isSepRow(r));
      const parts = ["<table>"];
      if (headerIdx >= 0) {
        parts.push(
          "<thead><tr>" +
            tableRows[headerIdx].map((c) => `<th>${c}</th>`).join("") +
            "</tr></thead>"
        );
      }
      parts.push("<tbody>");
      for (let i = 0; i < tableRows.length; i++) {
        if (i === headerIdx || isSepRow(tableRows[i])) continue;
        parts.push(
          "<tr>" + tableRows[i].map((c) => `<td>${c}</td>`).join("") + "</tr>"
        );
      }
      parts.push("</tbody></table>");
      out.push(parts.join(""));
      tableRows = [];
    };
    for (const line of lines) {
      const trimmed = line.trim();
      // 表格行：| a | b |（首尾都是 |）
      if (trimmed.startsWith("|") && trimmed.endsWith("|") && trimmed.length > 1) {
        closeLists();
        const cells = trimmed
          .slice(1, -1)
          .split("|")
          .map((c) => c.trim());
        tableRows.push(cells);
        continue;
      }
      flushTable();
      const h = trimmed.match(/^(#{1,6}) (.*)$/);
      const ul = trimmed.match(/^[-*] (.*)$/);
      const ol = trimmed.match(/^\d+\. (.*)$/);
      if (h) {
        closeLists();
        const level = h[1].length;
        out.push(`<h${level}>${h[2]}</h${level}>`);
      } else if (ul) {
        if (inOl) {
          out.push("</ol>");
          inOl = false;
        }
        if (!inUl) {
          out.push("<ul>");
          inUl = true;
        }
        out.push(`<li>${ul[1]}</li>`);
      } else if (ol) {
        if (inUl) {
          out.push("</ul>");
          inUl = false;
        }
        if (!inOl) {
          out.push("<ol>");
          inOl = true;
        }
        out.push(`<li>${ol[1]}</li>`);
      } else if (trimmed === "") {
        closeLists();
      } else if (/^\x00\d+\x00$/.test(trimmed)) {
        closeLists();
        out.push(trimmed); // 代码块占位符，不包 <p>
      } else {
        closeLists();
        out.push(`<p>${line}</p>`);
      }
    }
    closeLists();
    flushTable();

    // 5. 还原代码块和行内代码。
    let result = out.join("\n");
    result = result.replace(/\x00(\d+)\x00/g, (m, i) => codes[+i]);

    return result;
  }

  window.renderMd = renderMd;
})();
