'use strict';

// Terminal pane adapter: one small surface around xterm.js so app.js does not
// depend on the addon classes or the drawing configuration. The terminal is
// only an escape hatch; it never owns session state or Terminal Size policy.
(function () {
  const FONTS = {
    jetbrains: '"JetBrains Mono", "Cascadia Mono", "Noto Sans Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
    system: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
    cascadia: '"Cascadia Mono", "JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
    noto: '"Noto Sans Mono", "JetBrains Mono", "Cascadia Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'
  };

  const THEMES = {
    dark: {
      background: '#161616',
      foreground: '#fafafa',
      cursor: '#fafafa',
      cursorAccent: '#161616',
      selectionBackground: 'rgba(255, 255, 255, 0.2)'
    },
    light: {
      background: '#ffffff',
      foreground: '#161616',
      cursor: '#161616',
      cursorAccent: '#ffffff',
      selectionBackground: 'rgba(0, 0, 0, 0.16)'
    }
  };

  function create(container, options) {
    options = options || {};
    const initial = options.appearance || {};
    const term = new Terminal({
      fontFamily: FONTS[initial.fontFamily] || FONTS.jetbrains,
      fontSize: initial.fontSize || 14,
      cursorBlink: initial.cursorBlink !== false,
      // pipe-pane captures the pane's raw stream, where a bare LF does not
      // return to column 0. A real terminal's line discipline would; xterm
      // only does it when convertEol is on.
      convertEol: true,
      scrollback: 5000,
      theme: THEMES[initial.theme] || THEMES.light
    });

    const fitAddon = new FitAddon.FitAddon();
    term.loadAddon(fitAddon);

    let searchAddon = null;
    if (window.SearchAddon && window.SearchAddon.SearchAddon) {
      searchAddon = new window.SearchAddon.SearchAddon();
      term.loadAddon(searchAddon);
    }

    term.open(container);
    term.onData((data) => {
      if (options.onData) options.onData(data);
    });

    // Copy the terminal's own selection instead of sending ^C to the PTY.
    // Ctrl+C without a selection stays the shell/TUI interrupt; Ctrl+Shift+C
    // and Cmd+C are always copy, like a native terminal. Ctrl+Enter / Cmd+Enter
    // becomes Ctrl+J, the Claude TUI's newline key: the browser's Enter byte
    // would otherwise submit the prompt.
    term.attachCustomKeyEventHandler((ev) => {
      if (ev.type !== 'keydown') return true;
      if (options.ctrlEnterNewline && ev.key === 'Enter' && (ev.ctrlKey || ev.metaKey) &&
          !ev.altKey && !ev.shiftKey) {
        ev.preventDefault();
        if (options.onData) options.onData('\n');
        return false;
      }
      if (ev.altKey) return true;
      const mod = ev.ctrlKey || ev.metaKey;
      const key = (ev.key || '').toLowerCase();
      if (mod && key === 'c' && (ev.shiftKey || ev.metaKey || term.hasSelection())) {
        if (term.hasSelection() && options.onCopy) options.onCopy(term.getSelection());
        return false;
      }
      return true;
    });

    let observer = null;
    if ('ResizeObserver' in window) {
      observer = new ResizeObserver(() => {
        if (options.onResize) options.onResize();
      });
      observer.observe(container);
    } else {
      window.addEventListener('resize', () => {
        if (options.onResize) options.onResize();
      });
    }

    function fitTerminal() {
      if (!container.offsetWidth || !container.offsetHeight) return null;
      try { fitAddon.fit(); } catch (e) { return null; }
      return { cols: term.cols, rows: term.rows };
    }

    function setAppearance(a) {
      term.options.fontFamily = FONTS[a.fontFamily] || FONTS.jetbrains;
      term.options.fontSize = a.fontSize;
      term.options.cursorBlink = a.cursorBlink;
      term.options.theme = THEMES[a.theme] || THEMES.dark;
      fitTerminal();
    }

    return {
      // The adapter contract: feed output, resize the grid, inject input,
      // apply theme/fonts, and search the scrollback.
      feed(bytes) { term.write(bytes); },
      resize: fitTerminal,
      input(data) {
        if (options.onData) options.onData(data);
      },
      theme: setAppearance,
      search(query, direction) {
        if (!searchAddon) return;
        if (!query) {
          searchAddon.clearDecorations();
          return;
        }
        if (direction < 0) searchAddon.findPrevious(query, { incremental: true });
        else searchAddon.findNext(query, { incremental: true });
      },
      // Text the user selected, for the copy button and the context menu.
      selectionText() { return term.getSelection(); },
      hasSelection() { return term.hasSelection(); },
      clearSelection() { term.clearSelection(); },
      mouseTracking() {
        return !!(term.modes && term.modes.mouseTrackingMode && term.modes.mouseTrackingMode !== 'none');
      },
      // What is on screen right now, including wrapped rows. skipBottom leaves
      // out rows the page keeps clipped below the visible pane. Used when
      // nothing is selected, which is the common case for TUIs with mouse
      // reporting.
      visibleText(skipBottom) {
        const buf = term.buffer.active;
        const rows = Math.max(0, term.rows - (skipBottom || 0));
        const lines = [];
        for (let y = buf.viewportY; y < buf.viewportY + rows; y++) {
          const line = buf.getLine(y);
          if (line) lines.push(line.translateToString(true));
        }
        return lines.join('\n');
      },
      // Height of one character cell, used to size the clipped TUI input strip.
      cellHeight() {
        const screen = term.element && term.element.querySelector('.xterm-screen');
        return screen && term.rows ? screen.clientHeight / term.rows : 0;
      },
      // Convenience aliases used by the page.
      fit: fitTerminal,
      reset() { term.reset(); },
      focus() { term.focus(); },
      scrollToBottom() { term.scrollToBottom(); },
      setAppearance: setAppearance,
      dispose() {
        if (observer) observer.disconnect();
        term.dispose();
      }
    };
  }

  window.TerminalPane = { create: create, fonts: FONTS, themes: THEMES };
})();
