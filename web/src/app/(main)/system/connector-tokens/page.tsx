"use client";

import * as React from "react";

import { CopyIcon, KeyIcon, PlusIcon, RefreshCwIcon, Trash2Icon } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { intlLocale, t } from "@/i18n";
import { api } from "@/lib/api";
import type { APIToken } from "@/lib/types";

// When a date is present, render it in the operator's locale; otherwise "—".
function when(value?: string): string {
  if (!value) return "—";
  const d = new Date(value);
  return Number.isNaN(d.getTime()) ? "—" : d.toLocaleString(intlLocale);
}

export default function ConnectorTokensPage() {
  const [tokens, setTokens] = React.useState<APIToken[]>([]);
  const [loading, setLoading] = React.useState(true);
  const [loadErr, setLoadErr] = React.useState("");
  const [name, setName] = React.useState("");
  const [creating, setCreating] = React.useState(false);
  // The plaintext secret of the just-created token. It is shown once, here, and
  // never retrievable again — the backend stores only its hash.
  const [newSecret, setNewSecret] = React.useState<string | null>(null);

  const load = React.useCallback(async () => {
    setLoadErr("");
    try {
      setTokens(await api.apiTokens());
    } catch (e) {
      setLoadErr((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, []);

  React.useEffect(() => {
    void load();
  }, [load]);

  async function create() {
    if (creating) return;
    setCreating(true);
    try {
      const res = await api.createAPIToken(name.trim());
      setNewSecret(res.secret);
      setName("");
      await load();
    } catch (e) {
      toast.error(t("Could not create token: {msg}", { msg: (e as Error).message }));
    } finally {
      setCreating(false);
    }
  }

  async function revoke(tok: APIToken) {
    try {
      await api.revokeAPIToken(tok.id);
      toast.success(t("Token revoked"));
      await load();
    } catch (e) {
      toast.error(t("Could not revoke token: {msg}", { msg: (e as Error).message }));
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(t("Copied to clipboard"));
    } catch {
      toast.error(t("Could not copy — select and copy it manually"));
    }
  }

  // renderList keeps the loading / error / empty / table cases as flat early
  // returns rather than a nested ternary.
  function renderList() {
    if (loading) {
      return <p className="text-muted-foreground text-sm">{t("Loading…")}</p>;
    }
    if (loadErr) {
      return <p className="text-sm text-red-500">{loadErr}</p>;
    }
    if (tokens.length === 0) {
      return <p className="text-muted-foreground text-sm">{t("No tokens yet. Create one above.")}</p>;
    }
    return (
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t("Name")}</TableHead>
            <TableHead>{t("Token")}</TableHead>
            <TableHead>{t("Status")}</TableHead>
            <TableHead>{t("Created")}</TableHead>
            <TableHead>{t("Last used")}</TableHead>
            <TableHead className="text-right">{t("Actions")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {tokens.map((tok) => {
            const revoked = Boolean(tok.revoked_at);
            return (
              <TableRow key={tok.id} className={revoked ? "opacity-60" : undefined}>
                <TableCell className="font-medium">{tok.name || t("(unnamed)")}</TableCell>
                <TableCell>
                  <code className="font-mono text-xs">{tok.token_prefix}</code>
                </TableCell>
                <TableCell>
                  {revoked ? <Badge variant="outline">{t("Revoked")}</Badge> : <Badge>{t("Active")}</Badge>}
                </TableCell>
                <TableCell className="text-muted-foreground text-xs">{when(tok.created_at)}</TableCell>
                <TableCell className="text-muted-foreground text-xs">{when(tok.last_used_at)}</TableCell>
                <TableCell className="text-right">
                  {!revoked && (
                    <Button size="sm" variant="ghost" onClick={() => void revoke(tok)}>
                      <Trash2Icon className="size-3.5" /> {t("Revoke")}
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    );
  }

  return (
    <div className="flex flex-1 flex-col gap-4 md:gap-6">
      <div>
        <h1 className="flex items-center gap-2 text-xl font-semibold tracking-tight">
          <KeyIcon className="size-5 text-sky-500" /> {t("MCP connector tokens")}
        </h1>
        <p className="text-muted-foreground text-sm">
          {t(
            "Long-lived credentials for connecting Claude Code to this ARTEX over MCP. A token never expires until you revoke it, and it is accepted only on the MCP endpoint — not the rest of the console API.",
          )}
        </p>
      </div>

      {/* Create */}
      <Card>
        <CardHeader>
          <CardTitle className="text-base">{t("Create a token")}</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          <div className="flex flex-wrap items-end gap-2">
            <div className="flex flex-col gap-1">
              <Label htmlFor="token-name">{t("Name (for your reference)")}</Label>
              <Input
                id="token-name"
                className="w-64"
                placeholder={t("e.g. my-macbook claude code")}
                value={name}
                onChange={(e) => setName(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter") void create();
                }}
                maxLength={200}
              />
            </div>
            <Button onClick={() => void create()} disabled={creating}>
              <PlusIcon className="size-4" /> {t("Create token")}
            </Button>
          </div>

          {newSecret && (
            <div className="flex flex-col gap-2 rounded-md border border-amber-400/60 bg-amber-50 p-3 dark:bg-amber-950/30">
              <div className="text-sm font-medium text-amber-700 dark:text-amber-300">
                {t("Copy this token now — it is shown only once.")}
              </div>
              <div className="flex items-center gap-2">
                <code className="flex-1 break-all rounded bg-background px-2 py-1 font-mono text-xs">{newSecret}</code>
                <Button size="sm" variant="outline" onClick={() => void copy(newSecret)}>
                  <CopyIcon className="size-3.5" /> {t("Copy")}
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setNewSecret(null)}>
                  {t("Done")}
                </Button>
              </div>
              <div className="text-muted-foreground text-xs">
                {t("Connect with:")}{" "}
                <code className="break-all font-mono">
                  claude mcp add --transport http artex &lt;your-artex-url&gt;/api/mcp/serve --header "Authorization:
                  Bearer {newSecret}"
                </code>
              </div>
            </div>
          )}
        </CardContent>
      </Card>

      {/* List */}
      <Card>
        <CardHeader className="flex flex-row items-center justify-between">
          <CardTitle className="text-base">{t("Tokens")}</CardTitle>
          <Button size="sm" variant="ghost" onClick={() => void load()}>
            <RefreshCwIcon className="size-3.5" /> {t("Refresh")}
          </Button>
        </CardHeader>
        <CardContent>{renderList()}</CardContent>
      </Card>
    </div>
  );
}
