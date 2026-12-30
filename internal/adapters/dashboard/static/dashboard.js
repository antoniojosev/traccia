(function () {
  var chart = null;

  function draw() {
    var el = document.getElementById("timeseries-chart");
    if (!el || !window.uPlot) return;

    var points = [];
    try {
      points = JSON.parse(el.dataset.points || "[]") || [];
    } catch (e) {
      return;
    }

    var zone = el.dataset.zone || "UTC";
    var hourly = el.dataset.hourly === "true";
    var label = new Intl.DateTimeFormat("es", hourly
      ? { hour: "numeric", timeZone: zone }
      : { day: "numeric", month: "short", timeZone: zone });
    var format = function (seconds) { return label.format(new Date(seconds * 1000)); };
    var css = getComputedStyle(document.documentElement);
    var axis = { stroke: css.getPropertyValue("--muted"), grid: { stroke: css.getPropertyValue("--border"), width: 1 } };

    if (chart) chart.destroy();
    el.innerHTML = "";
    chart = new uPlot(
      {
        width: el.clientWidth - 32,
        height: 240,
        // Shows dates as the server split them, wherever the reader is.
        tzDate: function (seconds) { return uPlot.tzDate(new Date(seconds * 1000), zone); },
        scales: { y: { range: function (u, min, max) { return [0, Math.max(max, 4)]; } } },
        axes: [
          Object.assign({
            incrs: (hourly ? [1, 2, 3, 4, 6, 12] : [24, 48, 72, 168, 336, 720]).map(function (h) { return h * 3600; }),
            values: function (u, ticks) { return ticks.map(format); },
          }, axis),
          Object.assign({ incrs: [1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 5000, 10000] }, axis),
        ],
        series: [
          { label: hourly ? "Hora" : "Día", value: function (u, v) { return v == null ? "–" : format(v); } },
          { label: "Vistas", stroke: "#6ee7b7", fill: "rgba(110,231,183,0.12)", width: 2, points: { show: points.length < 40 } },
        ],
      },
      [
        points.map(function (p) { return new Date(p.bucket).getTime() / 1000; }),
        points.map(function (p) { return p.count; }),
      ],
      el
    );
  }

  document.addEventListener("DOMContentLoaded", function () {
    draw();
    // The chart is torn down whenever a filter swaps #overview.
    document.body.addEventListener("htmx:afterSwap", function (evt) {
      if (evt.detail.target.id === "overview") draw();
      else evt.detail.target.scrollIntoView({ block: "nearest" });
    });
    var pending;
    window.addEventListener("resize", function () {
      clearTimeout(pending);
      pending = setTimeout(draw, 150);
    });
  });
})();
