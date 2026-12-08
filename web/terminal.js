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
      background: '#191613',
      foreground: '#f3ece5',
      cursor: '#d97757',
      cursorAccent: '#191613',
      selectionBackground: 'rgba(217, 119, 87, 0.35)'
    },
    light: {
      background: '#fbf8f3',
      foreground: '#2b241f',
      cursor: '#c05a38',
      cursorAccent: '#ffffff',
      selectionBackground: 'rgba(192, 90, 56, 0.25)'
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
      theme: THEMES[initial.theme] || THEMES.dark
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
