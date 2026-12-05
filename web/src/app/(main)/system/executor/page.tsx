"use client";

import * as React from "react";

import Link from "next/link";

import { CheckIcon, CopyIcon, KeyIcon, RocketIcon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { intlLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import { setVisibleInterval } from "@/lib/polling";
import type { ExecutorStatus } from "@/lib/types";

const TOKEN_PLACEHOLDER = "<paste-your-artex_pat_-token>";

// CommandBlock shows a copy-pasteable shell line or prompt with a Copy button.
function CommandBlock({ text }: { text: string }) {
  const [copied, setCopied] = React.useState(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      toast.error(t("Could not copy — select and copy it manually"));
    }
  }
  return (
    <div className="flex items-start gap-2">
      <code className="flex-1 break-all rounded bg-muted px-2 py-1.5 font-mono text-xs">{text}</code>
      <Button size="sm" variant="outline" onClick={() => void copy()}>
        {copied ? <CheckIcon className="size-3.5" /> : <CopyIcon className="size-3.5" />} {t("Copy")}
      </Button>
    </div>
  );
}

function Step({ n, title, children }: { n: number; title: string; children: React.ReactNode }) {
  return (
    <div className="flex gap-3">
      <div className="flex size-6 shrink-0 items-center justify-center rounded-full bg-sky-500/15 font-semibold text-sky-600 text-xs">
        {n}
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-2">
        <div className="font-medium text-sm">{title}</div>
        {children}
      </div>
    </div>
  );
}

function lastSeen(iso?: string): string {
  if (!iso) return t("never");
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return t("never");
  const secs = Math.max(0, Math.round((Date.now() - d.getTime()) / 1000));
  if (secs < 90) return t("{n}s ago", { n: secs });
  return d.toLocaleString(intlLocale);
}

export default function ExecutorPage() {
  const [status, setStatus] = React.useState<ExecutorStatus | undefined>(undefined);
  const [err, setErr] = React.useState("");
  const [secret, setSecret] = React.useState<string | null>(null);
  const [creating, setCreating] = React.useState(false);
  const [taskId, setTaskId] = React.useState("");

  const load = React.useCallback(async () => {
    try {
      setStatus(await api.executorStatus());
      setErr("");
    } catch (e) {
      setErr((e as Error).message);
    }
  }, []);

  React.useEffect(() => {
    void load();
    return setVisibleInterval(load, 5000);
  }, [load]);

  async function createToken() {
    if (creating) return;
    setCreating(true);
    try {
      const res = await api.createAPIToken("claude code executor");
      setSecret(res.secret);
    } catch (e) {
      toast.error(t("Could not create token: {msg}", { msg: (e as Error).message }));
    } finally {
      setCreating(false);
    }
  }

  const origin = typeof window === "undefined" ? "http://localhost:8787" : window.location.origin;
  const token = secret ?? TOKEN_PLACEHOLDER;
  const connectCmd = `claude mcp add --transport http artex ${origin}/api/mcp/serve --header "Authorization: Bearer ${token}"`;
  const skillCmd = "mkdir -p ~/.claude/skills && cp -r docs/claude-code-executor ~/.claude/skills/artex-executor";
  const queues = status?.queues ?? [];
  const chosen = taskId || (queues[0] ? String(queues[0].task_id) : "<task-id>");
  const runPrompt = `Use the artex-executor skill on ARTEX task ${chosen}. Pull intents, run the checks in scope, report back, and keep going until the queue is empty.`;
  const connected = status?.connected === true;

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div>
        <h1 className="flex items-center gap-2 font-semibold text-xl tracking-tight">
          <RocketIcon className="size-5 text-sky-500" /> {t("Claude Code executor")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t(
            "Run a task's checks with your own Claude Code session while ARTEX plans and keeps the graph. Set up once, then flip any task to External or Hybrid on its Overview tab.",
          )}
        </p>
      </div>

      {/* Live status */}
      <Card>
        <CardContent className="flex flex-wrap items-center gap-x-6 gap-y-2 pt-4 text-sm">
          <div className="flex items-center gap-2">
            <span className={`size-2.5 rounded-full ${connected ? "bg-emerald-500" : "bg-muted-foreground/40"}`} />
            <span className="font-medium">{connected ? t("Connected") : t("Not connected")}</span>
            <span className="text-muted-foreground text-xs">
              {t("last connector activity: {when}", { when: lastSeen(status?.last_activity) })}
            </span>
          </div>
          <div className="text-muted-foreground">
            {t("Queue: {w} waiting · {l} leased · {e} expired", {
              w: status?.waiting ?? 0,
              l: status?.leased ?? 0,
              e: status?.expired ?? 0,
            })}
          </div>
          {err && <span className="text-red-500 text-xs">{err}</span>}
        </CardContent>
      </Card>

      {/* Setup */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("Setup")}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-5">
          <Step n={1} title={t("Create a connector token (once)")}>
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" onClick={() => void createToken()} disabled={creating || secret !== null}>
                <KeyIcon className="size-3.5" /> {t("Create token")}
              </Button>
              <Link className="text-muted-foreground text-xs underline" href="/system/connector-tokens">
                {t("Manage tokens")}
              </Link>
            </div>
            {secret && (
              <div className="rounded-md border border-amber-400/60 bg-amber-50 p-2 text-xs dark:bg-amber-950/30">
                {t("Shown only once — it is already filled into the command below. Copy that command now.")}
              </div>
            )}
          </Step>
          <Step n={2} title={t("Connect Claude Code to ARTEX (once, in your terminal)")}>
            <CommandBlock text={connectCmd} />
          </Step>
          <Step n={3} title={t("Install the executor skill (once, from your ARTEX checkout)")}>
            <CommandBlock text={skillCmd} />
          </Step>
          <Step n={4} title={t("Start the executor (each run, inside Claude Code)")}>
            {queues.length > 0 && (
              <NativeSelect size="sm" value={chosen} onChange={(e) => setTaskId(e.target.value)}>
                {queues.map((q) => (
                  <NativeSelectOption key={q.task_id} value={String(q.task_id)}>
                    {`#${q.task_id} ${q.name}`}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            )}
            <CommandBlock text={runPrompt} />
            {queues.length === 0 && (
              <p className="text-muted-foreground text-xs">
                {t(
                  "No external or hybrid tasks yet. Open a task, set Worker execution mode to External, and it will appear here.",
                )}
              </p>
            )}
          </Step>
        </CardContent>
      </Card>

      {/* Live queue */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("External tasks")}</CardTitle>
        </CardHeader>
        <CardContent>
          {queues.length === 0 ? (
            <p className="text-muted-foreground text-sm">{t("Nothing queued for the executor.")}</p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("Task")}</TableHead>
                  <TableHead>{t("Mode")}</TableHead>
                  <TableHead>{t("Waiting")}</TableHead>
                  <TableHead>{t("Leased")}</TableHead>
                  <TableHead>{t("Expired")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {queues.map((q) => (
                  <TableRow key={q.task_id}>
                    <TableCell>
                      <Link className="underline" href={`/function/tasks/detail?id=${q.task_id}`}>
                        {`#${q.task_id} ${q.name || t("(unnamed)")}`}
                      </Link>
                    </TableCell>
                    <TableCell>
                      <Badge variant="outline">{q.mode}</Badge>
                    </TableCell>
                    <TableCell>{q.waiting}</TableCell>
                    <TableCell>{q.leased}</TableCell>
                    <TableCell>{q.expired}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
