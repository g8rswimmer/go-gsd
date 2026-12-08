import { ScrollRegion } from "../ui";
import { useEffect, useRef, useState, type ReactNode } from "react";

/*
 * Small SVG charts for the reports. Each one measures its own width, so text
 * stays readable on a phone, and each comes with the numbers it draws (see
 * DataTable): a chart you can't read exactly is a chart you can't check.
 */

const HEIGHT = 300;
const PAD = { l: 52, r: 16, t: 14, b: 46 };

/** Tracks the width of the element the ref is attached to. */
function useWidth(initial = 640): [React.RefObject<HTMLDivElement>, number] {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(initial);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => setWidth(Math.max(280, Math.floor(el.clientWidth)));
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, width];
}

/** A round upper bound for an axis that must hold max. */
export function niceMax(max: number): number {
  if (max <= 0) return 1;
  const exp = Math.pow(10, Math.floor(Math.log10(max)));
  const f = max / exp;
  const nice = f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10;
  return nice * exp;
}

function yTicks(top: number): number[] {
  const step = top / 4;
  return [0, 1, 2, 3, 4].map((i) => Math.round(step * i * 100) / 100);
}

/** "2026-01-09" -> "Jan 9", without a time zone shifting the day. */
export function shortDate(d: string): string {
  const [y, m, day] = d.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, day)).toLocaleDateString(undefined, { month: "short", day: "numeric", timeZone: "UTC" });
}

export interface Series {
  name: string;
  values: (number | null)[];
  /** 0-5, picks a colour from the palette. */
  tone?: number;
  dashed?: boolean;
}

function Legend({ items }: { items: { name: string; tone: number; dashed?: boolean }[] }) {
  return (
    <ul className="legend">
      {items.map((s) => (
        <li key={s.name}>
          <svg width="22" height="10" aria-hidden="true">
            <line x1="0" y1="5" x2="22" y2="5" className={`stroke tone-${s.tone}`} strokeWidth="3" strokeDasharray={s.dashed ? "5 3" : undefined} />
          </svg>
          {s.name}
        </li>
      ))}
    </ul>
  );
}

function Axes({
  width, top, labels, xAt, yAt, yTitle, every,
}: {
  width: number; top: number; labels: string[]; xAt: (i: number) => number; yAt: (v: number) => number; yTitle?: string; every: number;
}) {
  return (
    <g className="axes">
      {yTicks(top).map((v) => (
        <g key={v}>
          <line x1={PAD.l} x2={width - PAD.r} y1={yAt(v)} y2={yAt(v)} className="grid" />
          <text x={PAD.l - 8} y={yAt(v) + 4} textAnchor="end">{v}</text>
        </g>
      ))}
      {labels.map((l, i) =>
        i % every === 0 ? (
          <text key={i} x={xAt(i)} y={HEIGHT - PAD.b + 18} textAnchor="middle">{l}</text>
        ) : null,
      )}
      {yTitle && (
        <text transform={`rotate(-90 14 ${(PAD.t + HEIGHT - PAD.b) / 2})`} x="14" y={(PAD.t + HEIGHT - PAD.b) / 2} textAnchor="middle" className="axis-title">
          {yTitle}
        </text>
      )}
    </g>
  );
}

function labelEvery(count: number, width: number): number {
  const fit = Math.max(1, Math.floor((width - PAD.l - PAD.r) / 64));
  return Math.max(1, Math.ceil(count / fit));
}

export function Chart({ label, children }: { label: string; children: (width: number) => ReactNode }) {
  const [ref, width] = useWidth();
  return (
    <div ref={ref} className="chart">
      <svg role="img" aria-label={label} width={width} height={HEIGHT} viewBox={`0 0 ${width} ${HEIGHT}`}>
        {children(width)}
      </svg>
    </div>
  );
}

/** Lines over a shared set of labels. */
export function LineChart({ label, labels, series, yTitle, max }: { label: string; labels: string[]; series: Series[]; yTitle?: string; max?: number }) {
  const all = series.flatMap((s) => s.values.filter((v): v is number => v !== null));
  const top = niceMax(max ?? Math.max(1, ...all));
  return (
    <>
      <Chart label={label}>
        {(width) => {
          const n = Math.max(1, labels.length - 1);
          const xAt = (i: number) => PAD.l + ((width - PAD.l - PAD.r) * i) / n;
          const yAt = (v: number) => HEIGHT - PAD.b - ((HEIGHT - PAD.t - PAD.b) * v) / top;
          return (
            <>
              <Axes width={width} top={top} labels={labels} xAt={xAt} yAt={yAt} yTitle={yTitle} every={labelEvery(labels.length, width)} />
              {series.map((s, si) => {
                const pts = s.values.map((v, i) => (v === null ? null : [xAt(i), yAt(v)] as const));
                const d = pts.map((p, i) => (p ? `${pts[i - 1] ? "L" : "M"}${p[0]},${p[1]}` : "")).join(" ");
                return (
                  <g key={s.name}>
                    <path d={d} fill="none" className={`stroke tone-${s.tone ?? si}`} strokeWidth="2.5" strokeDasharray={s.dashed ? "6 4" : undefined} />
                    {labels.length <= 31 &&
                      pts.map((p, i) =>
                        p && !s.dashed ? (
                          <circle key={i} cx={p[0]} cy={p[1]} r="3.5" className={`fill tone-${s.tone ?? si}`}>
                            <title>{`${s.name}, ${labels[i]}: ${s.values[i]}`}</title>
                          </circle>
                        ) : null,
                      )}
                  </g>
                );
              })}
            </>
          );
        }}
      </Chart>
      <Legend items={series.map((s, i) => ({ name: s.name, tone: s.tone ?? i, dashed: s.dashed }))} />
    </>
  );
}

/** Grouped bars: one group per label, one bar per series. */
export function BarChart({ label, labels, series, yTitle }: { label: string; labels: string[]; series: Series[]; yTitle?: string }) {
  const top = niceMax(Math.max(1, ...series.flatMap((s) => s.values.filter((v): v is number => v !== null))));
  return (
    <>
      <Chart label={label}>
        {(width) => {
          const group = (width - PAD.l - PAD.r) / Math.max(1, labels.length);
          const bar = Math.min(34, (group * 0.78) / series.length);
          const xAt = (i: number) => PAD.l + group * (i + 0.5);
          const yAt = (v: number) => HEIGHT - PAD.b - ((HEIGHT - PAD.t - PAD.b) * v) / top;
          return (
            <>
              <Axes width={width} top={top} labels={labels} xAt={xAt} yAt={yAt} yTitle={yTitle} every={labelEvery(labels.length, width)} />
              {series.map((s, si) =>
                s.values.map((v, i) =>
                  v === null ? null : (
                    <rect
                      key={`${s.name}${i}`}
                      x={xAt(i) - (bar * series.length) / 2 + bar * si}
                      y={yAt(v)}
                      width={Math.max(1, bar - 2)}
                      height={Math.max(0, HEIGHT - PAD.b - yAt(v))}
                      className={`fill tone-${s.tone ?? si}`}
                    >
                      <title>{`${s.name}, ${labels[i]}: ${v}`}</title>
                    </rect>
                  ),
                ),
              )}
            </>
          );
        }}
      </Chart>
      {series.length > 1 && <Legend items={series.map((s, i) => ({ name: s.name, tone: s.tone ?? i }))} />}
    </>
  );
}

/** Stacked areas: the first series is at the bottom. Used for the cumulative flow diagram. */
export function StackedArea({ label, labels, series, yTitle }: { label: string; labels: string[]; series: { name: string; counts: number[]; tone: number }[]; yTitle?: string }) {
  const totals = labels.map((_, i) => series.reduce((sum, s) => sum + s.counts[i], 0));
  const top = niceMax(Math.max(1, ...totals));
  return (
    <>
      <Chart label={label}>
        {(width) => {
          const n = Math.max(1, labels.length - 1);
          const xAt = (i: number) => PAD.l + ((width - PAD.l - PAD.r) * i) / n;
          const yAt = (v: number) => HEIGHT - PAD.b - ((HEIGHT - PAD.t - PAD.b) * v) / top;
          const below = labels.map(() => 0);
          return (
            <>
              <Axes width={width} top={top} labels={labels} xAt={xAt} yAt={yAt} yTitle={yTitle} every={labelEvery(labels.length, width)} />
              {series.map((s) => {
                const lower = [...below];
                const upper = s.counts.map((c, i) => below[i] + c);
                upper.forEach((u, i) => (below[i] = u));
                const d =
                  upper.map((u, i) => `${i ? "L" : "M"}${xAt(i)},${yAt(u)}`).join(" ") +
                  " " +
                  lower.map((_, i) => `L${xAt(labels.length - 1 - i)},${yAt(lower[labels.length - 1 - i])}`).join(" ") +
                  " Z";
                return (
                  <path key={s.name} d={d} className={`fill tone-${s.tone} area`}>
                    <title>{s.name}</title>
                  </path>
                );
              })}
            </>
          );
        }}
      </Chart>
      <Legend items={[...series].reverse().map((s) => ({ name: s.name, tone: s.tone }))} />
    </>
  );
}

export interface ControlPoint {
  key: string;
  title: string;
  at: number; // epoch ms
  atLabel: string;
  days: number;
  average: number;
  lower: number;
  upper: number;
}

/** Cycle time per ticket as dots, with its rolling average and a one-deviation band (FR-34, FR-59). */
export function ControlChart({ label, points }: { label: string; points: ControlPoint[] }) {
  const top = niceMax(Math.max(1, ...points.map((p) => Math.max(p.days, p.upper))));
  const t0 = Math.min(...points.map((p) => p.at));
  const t1 = Math.max(...points.map((p) => p.at));
  return (
    <>
      <Chart label={label}>
        {(width) => {
          const xAt = (t: number) => PAD.l + (t1 === t0 ? (width - PAD.l - PAD.r) / 2 : ((width - PAD.l - PAD.r) * (t - t0)) / (t1 - t0));
          const yAt = (v: number) => HEIGHT - PAD.b - ((HEIGHT - PAD.t - PAD.b) * v) / top;
          const ticks = 5;
          const dateLabels = Array.from({ length: ticks }, (_, i) => t0 + ((t1 - t0) * i) / (ticks - 1));
          const band =
            points.map((p, i) => `${i ? "L" : "M"}${xAt(p.at)},${yAt(p.upper)}`).join(" ") +
            " " +
            [...points].reverse().map((p) => `L${xAt(p.at)},${yAt(p.lower)}`).join(" ") +
            " Z";
          const line = points.map((p, i) => `${i ? "L" : "M"}${xAt(p.at)},${yAt(p.average)}`).join(" ");
          return (
            <>
              <Axes width={width} top={top} labels={[]} xAt={() => 0} yAt={yAt} yTitle="Days" every={1} />
              {dateLabels.map((t, i) => (
                <text key={i} x={xAt(t)} y={HEIGHT - PAD.b + 18} textAnchor="middle" className="axes-text">
                  {new Date(t).toLocaleDateString(undefined, { month: "short", day: "numeric", timeZone: "UTC" })}
                </text>
              ))}
              <path d={band} className="fill tone-1 band" />
              <path d={line} fill="none" className="stroke tone-1" strokeWidth="2.5" />
              {points.map((p) => (
                <circle key={p.key} cx={xAt(p.at)} cy={yAt(p.days)} r="4" className="fill tone-0 dot">
                  <title>{`${p.key} ${p.title}: ${p.days} days, resolved ${p.atLabel}`}</title>
                </circle>
              ))}
            </>
          );
        }}
      </Chart>
      <Legend items={[{ name: "Ticket", tone: 0 }, { name: "Rolling average", tone: 1 }, { name: "One standard deviation", tone: 1, dashed: true }]} />
    </>
  );
}

/** The numbers behind a chart, collapsed until asked for. */
export function DataTable({ caption, columns, rows }: { caption: string; columns: string[]; rows: (string | number | null)[][] }) {
  return (
    <details className="data-table">
      <summary>Show the numbers</summary>
      <ScrollRegion label="Chart data">
        <table>
          <caption className="sr-only">{caption}</caption>
          <thead>
            <tr>{columns.map((c) => (<th key={c} scope="col">{c}</th>))}</tr>
          </thead>
          <tbody>
            {rows.map((r, i) => (
              <tr key={i}>{r.map((v, j) => (j === 0 ? <th key={j} scope="row">{v}</th> : <td key={j}>{v ?? ""}</td>))}</tr>
            ))}
          </tbody>
        </table>
      </ScrollRegion>
    </details>
  );
}
