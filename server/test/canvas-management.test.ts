/**
 * 多画布管理：新建、切换/列表、改名、删除各自独立 revision，并在服务重启后保持顺序与标题。
 */
import { expect, test } from "bun:test";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { loadConfig } from "../src/config.ts";
import { startService } from "../src/service.ts";
import { connectToService } from "./support/pipe.ts";

test("多画布各自 revision，重启后顺序与标题保持", async () => {
  const dir = mkdtempSync(join(tmpdir(), "dw-canvas-manage-"));
  let service = await startService(loadConfig({ DW_DATA_DIR: dir }), { forceFileCredentials: true, tools: [] });
  let pipe = connectToService(service);
  try {
    const conversation = await service.conversations.create({});
    const first = (await pipe.client.request("canvas.create", {
      conversationId: conversation.id, title: "Flow", templateId: "blank_canvas",
    })) as { canvas: { id: string; revision: number } };
    const second = (await pipe.client.request("canvas.create", {
      conversationId: conversation.id, title: "SWOT", templateId: "swot_analysis", content: { strengths: "Brand" },
    })) as { canvas: { id: string; revision: number } };
    expect(first.canvas.revision).toBe(1);
    expect(second.canvas.revision).toBe(1);

    const listed = (await pipe.client.request("canvas.list", { conversationId: conversation.id })) as { canvases: { id: string; title: string }[] };
    expect(listed.canvases.map((canvas) => canvas.title)).toEqual(["Flow", "SWOT"]);

    const renamed = (await pipe.client.request("canvas.rename", {
      conversationId: conversation.id, canvasId: first.canvas.id, title: "Signup flow",
    })) as { canvas: { revision: number } };
    expect(renamed.canvas.revision).toBe(2);
    await pipe.client.request("canvas.apply", {
      conversationId: conversation.id, canvasId: first.canvas.id, baseRevision: 2,
      ops: [{ op: "update_node", id: "n_missing", patch: {} }],
    }).catch(() => undefined);

    const afterRename = (await pipe.client.request("canvas.get", { conversationId: conversation.id, canvasId: second.canvas.id })) as { canvas: { revision: number } };
    expect(afterRename.canvas.revision).toBe(1);

    await pipe.client.request("canvas.delete", { conversationId: conversation.id, canvasId: second.canvas.id });
    const remaining = (await pipe.client.request("canvas.list", { conversationId: conversation.id })) as { canvases: { title: string }[] };
    expect(remaining.canvases.map((canvas) => canvas.title)).toEqual(["Signup flow"]);

    pipe.close();
    await service.stop();
    service = await startService(loadConfig({ DW_DATA_DIR: dir }), { forceFileCredentials: true, tools: [] });
    pipe = connectToService(service);
    const reopened = (await pipe.client.request("canvas.list", { conversationId: conversation.id })) as { canvases: { title: string; revision: number }[] };
    expect(reopened.canvases.map((canvas) => [canvas.title, canvas.revision])).toEqual([["Signup flow", 2]]);
  } finally {
    pipe.close();
    await service.stop();
    rmSync(dir, { recursive: true, force: true });
  }
}, 30_000);
