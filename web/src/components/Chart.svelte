<script lang="ts">
  import uPlot from 'uplot';
  import 'uplot/dist/uPlot.min.css';
  import { onDestroy, untrack } from 'svelte';

  interface Series {
    label: string;
    values: (number | null)[];
    /** A Compare Baseline (D54): dashed, in the colour of the series it shadows. */
    baseline?: boolean;
  }
  interface Props {
    /** X values in epoch seconds. */
    xs: number[];
    series: Series[];
    bars?: boolean;
    height?: number;
    /** Called with the dragged range, in epoch ms. */
    onselect?: (start: number, end: number) => void;
  }
  let { xs, series, bars = false, height = 120, onselect }: Props = $props();

  const COLORS = ['#2563eb', '#ea580c', '#7c3aed', '#0891b2', '#16a34a', '#db2777'];
  const BASELINE_DASH = [5, 4];
  let el: HTMLDivElement;

  /** A Baseline series takes the colour of the current series it shadows. */
  function colorIndex(i: number): number {
    if (!series[i].baseline) return i;
    const current = series.filter((s) => !s.baseline).length;
    return i - current;
  }
  let plot: uPlot | null = null;
  let observer: ResizeObserver | null = null;

  function build() {
    plot?.destroy();
    if (!el) return;
    const muted = getComputedStyle(document.documentElement).getPropertyValue('--muted').trim() || '#888';
    const grid = getComputedStyle(document.documentElement).getPropertyValue('--border').trim() || '#ddd';
    const opts: uPlot.Options = {
      width: el.clientWidth || 600,
      height,
      legend: { show: series.length > 1 },
      cursor: { drag: { x: true, y: false, setScale: false } },
      select: { show: true, left: 0, top: 0, width: 0, height: 0 },
      scales: { x: { time: true }, y: { range: (_u, _min, max) => [0, Math.max(1, max) * 1.1] } },
      axes: [
        { stroke: muted, grid: { stroke: grid, width: 1 }, ticks: { stroke: grid } },
        { stroke: muted, grid: { stroke: grid, width: 1 }, ticks: { stroke: grid }, size: 48 },
      ],
      series: [
        {},
        ...series.map((s, i) => ({
          label: s.label,
          stroke: COLORS[colorIndex(i) % COLORS.length],
          dash: s.baseline ? BASELINE_DASH : undefined,
          spanGaps: series.some((x) => x.baseline),
          fill: bars ? COLORS[i % COLORS.length] + 'aa' : undefined,
          width: bars ? 0 : 1.5,
          paths: bars ? uPlot.paths.bars!({ size: [0.9, 40] }) : undefined,
          points: { show: !bars && xs.length < 60 },
        })),
      ],
      hooks: {
        setSelect: [
          (u) => {
            if (!onselect || u.select.width < 3) return;
            const min = u.posToVal(u.select.left, 'x');
            const max = u.posToVal(u.select.left + u.select.width, 'x');
            u.setSelect({ left: 0, top: 0, width: 0, height: 0 }, false);
            onselect(Math.floor(min * 1000), Math.ceil(max * 1000));
          },
        ],
      },
    };
    plot = new uPlot(opts, [xs, ...series.map((s) => s.values)] as uPlot.AlignedData, el);
  }

  $effect(() => {
    // Rebuild when data changes.
    void xs;
    void series;
    untrack(build);
  });

  $effect(() => {
    // Resize in place (no rebuild) when the height changes, e.g. while dragging a splitter.
    const h = height;
    untrack(() => plot?.setSize({ width: el.clientWidth, height: h }));
  });

  $effect(() => {
    observer = new ResizeObserver(() => plot?.setSize({ width: el.clientWidth, height }));
    observer.observe(el);
    return () => observer?.disconnect();
  });

  onDestroy(() => plot?.destroy());
</script>

<div class="chart" bind:this={el}></div>

<style>
  .chart { width: 100%; }
</style>
