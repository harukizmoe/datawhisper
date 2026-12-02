import { existsSync, renameSync } from "node:fs";
import { join } from "node:path";

export const WORKSPACE_META_DIR = ".datawhisper";
export const WORKSPACE_CACHE_DIR = ".datawhisper_cache";

const LEGACY_DIRS: ReadonlyArray<readonly [string, string]> = [
  [".zhixi", WORKSPACE_META_DIR],
  [".baa_cache", WORKSPACE_CACHE_DIR],
];

/** 旧版本写在用户工作区里的隐藏目录改成新名字；目标已存在时不动。 */
export function migrateWorkspaceDirs(workdir: string): void {
  for (const [legacy, current] of LEGACY_DIRS) {
    const oldPath = join(workdir, legacy);
    const newPath = join(workdir, current);
    if (!existsSync(oldPath) || existsSync(newPath)) continue;
    try {
      renameSync(oldPath, newPath);
    } catch {
      // 跨设备或权限不足时迁移失败，读路径仍按新名字查找。
    }
  }
}

/** 工作区元数据目录下的路径，读取前先做一次旧目录迁移。 */
export function metaPath(workdir: string, ...parts: string[]): string {
  migrateWorkspaceDirs(workdir);
  return join(workdir, WORKSPACE_META_DIR, ...parts);
}

/** 工作区的 Parquet 缓存目录，同样先迁移旧名字。 */
export function workspaceCacheDir(workdir: string): string {
  migrateWorkspaceDirs(workdir);
  return join(workdir, WORKSPACE_CACHE_DIR);
}
