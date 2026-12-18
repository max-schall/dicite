// Vergrößert die Seite passend zum Fenster (große Bildschirme, Beamer).
// data-breite / data-hoehe am <script>-Tag: Bezugsgröße der Seite in Pixeln (Höhe optional).
(() => {
  const tag = document.currentScript;
  const breite = Number(tag.dataset.breite || 1200), hoehe = Number(tag.dataset.hoehe || 0);
  const skalieren = () => {
    let z = innerWidth / breite;
    if (hoehe) z = Math.min(z, innerHeight / hoehe);
    z = Math.max(1, Math.min(z, 2.2)).toFixed(3);
    document.body.style.zoom = z;
    document.body.style.setProperty("--zoom", z);   // für Breiten in vw (vw kennt den Zoom nicht)
  };
  addEventListener("resize", skalieren);
  skalieren();
})();
