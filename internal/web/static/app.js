// Glue between the server's #train fragment and the chessground board. The server owns all training rules: each
// fragment carries the board state as data- attributes, and this script only draws it and posts the user's moves.
import { Chessground } from '/static/vendor/chessground.min.js';

const boardEl = document.getElementById('board');

if (boardEl) {
  const cg = Chessground(boardEl, {
    coordinates: true,
    animation: { enabled: true, duration: 220 },
    highlight: { lastMove: true, check: true },
    movable: { free: false, showDests: true, events: { after: onMove } },
    premovable: { enabled: false },
    draggable: { enabled: true, showGhost: true },
    drawable: {
      enabled: true,
      visible: true,
      // The hint ("play this move") must stand out from the study's own dark-blue plan-switch arrows.
      brushes: { paleBlue: { key: 'pb', color: '#2f9bff', opacity: 0.8, lineWidth: 15 } },
    },
  });

  function data() {
    const el = document.getElementById('train');
    return el ? el.dataset : null;
  }

  function apply() {
    const d = data();
    if (!d) return;
    const movable = d.movable === 'true';
    cg.set({
      fen: d.fen.split(' ')[0],
      orientation: d.orientation,
      turnColor: d.turn,
      lastMove: d.lastmove ? d.lastmove.split(',') : undefined,
      movable: {
        color: movable ? d.turn : undefined,
        dests: movable ? new Map(Object.entries(JSON.parse(d.dests || '{}'))) : new Map(),
      },
    });
    cg.setAutoShapes(JSON.parse(d.shapes || '[]'));
  }

  function onMove(orig, dest) {
    const d = data();
    if (!d) return;
    let uci = orig + dest;
    const piece = cg.state.pieces.get(dest);
    if (piece && piece.role === 'pawn' && (dest[1] === '8' || dest[1] === '1')) uci += 'q';
    cg.setAutoShapes([]);
    htmx.ajax('POST', '/train/move', {
      target: '#train',
      swap: 'outerHTML',
      values: { ply: d.ply, uci },
    });
  }

  document.body.addEventListener('htmx:afterSettle', apply);
  // A failed request leaves the old fragment; redraw it so the board doesn't keep a move the server never took.
  document.body.addEventListener('htmx:responseError', apply);
  document.body.addEventListener('htmx:sendError', apply);
  apply();

  // Arrow keys step through Review line.
  document.addEventListener('keydown', (e) => {
    const id = e.key === 'ArrowLeft' ? 'review-prev' : e.key === 'ArrowRight' ? 'review-next' : null;
    const btn = id && document.getElementById(id);
    if (btn && !btn.disabled) btn.click();
  });
}
