"use client";

import * as React from "react";

import Link from "next/link";

import { CheckIcon, PauseIcon, PlayIcon, RadarIcon, XIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { Activity, ExecutionMode, ExecutorStatus, Finding, InterceptPending, Task } from "@/lib/types";

// Tasks worth showing on the board: anything not finished, plus the most recent
// finished ones are left to the Tasks page.
const LIVE_STATUSES = new Set(["created", "queued", "running", "paused"]);

function taskTitle(task: Task): string {
  return task.name?.trim() || task.description || `#${task.id}`;
}

function hhmm(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function SeverityCounts({ f }: { f?: Task["findings"] }) {
  if (!f) return <span className="text-muted-foreground text-xs">—</span>;
  const parts: string[] = [];
  if (f.critical) parts.push(t("{n} crit", { n: f.critical }));
  if (f.high) parts.push(t("{n} high", { n: f.high }));
  if (f.medium) parts.push(t("{n} med", { n: f.medium }));
  if (f.low) parts.push(t("{n} low", { n: f.low }));
  return <span className="text-xs">{parts.length ? parts.join(" · ") : t("none yet")}</span>;
}

export default function MissionControlPage() {
  const [tasks, setTasks] = React.useState<Task[]>([]);
  const [executor, setExecutor] = React.useState<ExecutorStatus | undefined>(undefined);
  const [pending, setPending] = React.useState<InterceptPending[]>([]);
  const [feed, setFeed] = React.useState<Activity[]>([]);
  const [findings, setFindings] = React.useState<Finding[]>([]);
  const [err, setErr] = React.useState("");

  // Each panel loads independently: one failing endpoint must not blank the board.
  const load = React.useCallback(async () => {
    const results = await Promise.allSettled([
      api.tasks(),
      api.executorStatus(),
      api.interceptPending(),
      api.activity(undefined, { limit: 25 }),
      api.findings(),
    ]);
    const [tr, ex, ip, ac, fi] = results;
    if (tr.status === "fulfilled") setTasks(tr.value.tasks);
    if (ex.status === "fulfilled") setExecutor(ex.value);
    if (ip.status === "fulfilled") setPending(ip.value.filter((p) => p.status === "pending"));
    if (ac.status === "fulfilled") setFeed(ac.value.items.slice().reverse());
    if (fi.status === "fulfilled") {
      setFindings(
        fi.value
          .slice()
          .sort((a, b) => b.ts.localeCompare(a.ts))
          .slice(0, 8),
      );
    }
    const failed = results.find((r) => r.status === "rejected");
    setErr(failed && failed.status === "rejected" ? (failed.reason as Error).message : "");
  }, []);

  React.useEffect(() => {
    void load();
    return setVisibleInterval(load, 5000);
  }, [load]);

  async function decide(id: number, decision: "allowed" | "denied") {
    try {
      await api.interceptDecide(id, decision);
      await load();
    } catch (e) {
      toast.error((e as Error).message);
    }
  }

  async function control(id: string, action: "pause" | "resume") {
    try {
      await api.controlTask(id, action);
      await load();
    } catch (e) {
      toast.error((e as Error).message);
    }
  }

  async function setMode(id: string, mode: ExecutionMode) {
    try {
      await api.setTaskExecutionMode(id, mode);
      await load();
    } catch (e) {
      toast.error((e as Error).message);
    }
  }

  const live = tasks.filter((x) => LIVE_STATUSES.has(x.status));
  const stalled = live.filter((x) => x.status === "running" && x.engine_mode === "stalled");
  const queueByTask = new Map((executor?.queues ?? []).map((q) => [String(q.task_id), q]));
  const needs = pending.length + stalled.length;
  const connected = executor?.connected === true;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h1 className="flex items-center gap-2 font-semibold text-xl tracking-tight">
            <RadarIcon className="size-5 text-sky-500" /> {t("Mission control")}
          </h1>
          <p className="text-muted-foreground text-sm">
            {t("Everything that needs you, every live task, and what is happening now — one screen.")}
          </p>
        </div>
        <Link className="flex items-center gap-2 text-sm" href="/system/executor">
          <span className={`size-2.5 rounded-full ${connected ? "bg-emerald-500" : "bg-muted-foreground/40"}`} />
          {connected ? t("Executor connected") : t("Executor not connected")}
          <span className="text-muted-foreground text-xs">{t("queue {n} waiting", { n: executor?.waiting ?? 0 })}</span>
        </Link>
      </div>
      {err && <p className="text-red-500 text-xs">{err}</p>}

      {/* Needs you */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("Needs you ({n})", { n: needs })}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          {needs === 0 && <p className="text-muted-foreground text-sm">{t("Nothing is waiting on you.")}</p>}
          {pending.map((p) => (
            <div key={`p${p.id}`} className="flex flex-wrap items-center gap-2 rounded-md border px-2.5 py-2 text-sm">
              <Badge variant="outline">{t("approval")}</Badge>
              <span className="min-w-0 flex-1 truncate">
                {t("{agent} wants to run {tool}", { agent: p.agent_name, tool: p.tool_name })}
                {p.reason ? <span className="text-muted-foreground"> — {p.reason}</span> : null}
              </span>
              <Button size="sm" onClick={() => void decide(p.id, "allowed")}>
                <CheckIcon className="size-3.5" /> {t("Allow")}
              </Button>
              <Button size="sm" variant="outline" onClick={() => void decide(p.id, "denied")}>
                <XIcon className="size-3.5" /> {t("Deny")}
              </Button>
            </div>
          ))}
          {stalled.map((x) => (
            <div key={`s${x.id}`} className="flex flex-wrap items-center gap-2 rounded-md border px-2.5 py-2 text-sm">
              <Badge variant="outline">{t("stalled")}</Badge>
              <span className="min-w-0 flex-1 truncate">{t("{task} has stalled", { task: taskTitle(x) })}</span>
              <Link className="underline" href={`/function/tasks/detail?id=${x.id}`}>
                {t("Open")}
              </Link>
            </div>
          ))}
        </CardContent>
      </Card>

      {/* Tasks */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("Live tasks ({n})", { n: live.length })}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-2">
          {live.length === 0 && <p className="text-muted-foreground text-sm">{t("No live tasks.")}</p>}
          {live.map((x) => {
            const q = queueByTask.get(x.id);
            const paused = x.status === "paused" || x.paused === true;
            return (
              <div
                key={x.id}
                className="flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-md border px-2.5 py-2 text-sm"
              >
                <Link
                  className="min-w-0 max-w-xs flex-1 truncate font-medium underline"
                  href={`/function/tasks/detail?id=${x.id}`}
                >
                  {`#${x.id} ${taskTitle(x)}`}
                </Link>
                <Badge variant="outline">{x.status}</Badge>
                <NativeSelect
                  size="sm"
                  value={x.execution_mode ?? "internal"}
                  onChange={(e) => void setMode(x.id, e.target.value as ExecutionMode)}
                >
                  <NativeSelectOption value="internal">{t("Internal")}</NativeSelectOption>
                  <NativeSelectOption value="external">{t("External")}</NativeSelectOption>
                  <NativeSelectOption value="hybrid">{t("Hybrid")}</NativeSelectOption>
                </NativeSelect>
                <span className="text-muted-foreground text-xs">
                  {q ? t("queue {w}/{l}/{e}", { w: q.waiting, l: q.leased, e: q.expired }) : t("queue —")}
                </span>
                <SeverityCounts f={x.findings} />
                <Button size="sm" variant="ghost" onClick={() => void control(x.id, paused ? "resume" : "pause")}>
                  {paused ? <PlayIcon className="size-3.5" /> : <PauseIcon className="size-3.5" />}{" "}
                  {paused ? t("Resume") : t("Pause")}
                </Button>
              </div>
            );
          })}
        </CardContent>
      </Card>

      {/* Feed + findings */}
      <div className="grid gap-4 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Live feed")}</CardTitle>
          </CardHeader>
          <CardContent className="flex max-h-96 flex-col gap-1 overflow-y-auto text-xs">
            {feed.length === 0 && <p className="text-muted-foreground">{t("No activity yet.")}</p>}
            {feed.map((a) => (
              <div key={a.seq} className="flex gap-2">
                <span className="shrink-0 text-muted-foreground tabular-nums">{hhmm(a.ts)}</span>
                <span className="shrink-0 text-muted-foreground">{a.worker}</span>
                <span className={`min-w-0 truncate ${a.is_error ? "text-red-500" : ""}`}>{a.summary}</span>
              </div>
            ))}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{t("Latest findings")}</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col gap-1.5 text-sm">
            {findings.length === 0 && <p className="text-muted-foreground text-xs">{t("No findings yet.")}</p>}
            {findings.map((f) => (
              <div key={f.id} className="flex items-center gap-2">
                <Badge variant="outline">{f.severity}</Badge>
                <span className="min-w-0 flex-1 truncate">{f.name || f.vulnclass}</span>
                <span className="text-muted-foreground text-xs tabular-nums">{hhmm(f.ts)}</span>
              </div>
            ))}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
