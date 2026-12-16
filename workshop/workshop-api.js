// 工坊本地回环 HTTP 通信层：统一 JSON 解析、友好错误翻译与语义化路由调用

import { translateFriendlyError } from './prompt-kit.js';

export function createWorkshopApi(customFetch = null) {
  async function api(path, options = {}) {
    const fetchFn = customFetch || globalThis.fetch;
    let res;
    try {
      res = await fetchFn(path, {
        headers: options.body ? { 'Content-Type': 'application/json' } : undefined,
        ...options,
      });
    } catch (err) {
      throw Object.assign(new Error(translateFriendlyError(err?.message || 'networkerror', 0)), { status: 0 });
    }
    const data = await res.json().catch(() => ({ ok: false, error: `HTTP ${res.status}` }));
    if (!res.ok || data.ok === false) {
      const rawErr = data.error || data.message || `HTTP ${res.status}`;
      const msg = translateFriendlyError(rawErr, res.status);
      throw Object.assign(new Error(msg), { status: res.status, code: data.code || '', rawError: rawErr, data });
    }
    return data;
  }

  const postJson = (path, body = {}) => api(path, { method: 'POST', body: JSON.stringify(body) });

  return {
    api,
    postJson,
    getState: () => api('/api/state'),
    getPacks: () => api('/api/packs'),
    patchSettings: (patch) => postJson('/api/settings', patch),
    resetPosition: () => postJson('/api/reset-position'),
    openPacksDir: () => postJson('/api/packs/open-dir'),
    checkUpdate: () => postJson('/api/update/check'),
    openUpdateDownload: () => postJson('/api/update/open'),
    dismissUpdate: (body = {}) => postJson('/api/update/dismiss', body),
    getAgentsStatus: () => api('/api/agents/status'),
    connectAgent: (client, force = false) => postJson('/api/agents/connect', { client, force: Boolean(force) }),
    disconnectAgent: (client) => postJson('/api/agents/disconnect', { client, force: false }),
    testCompanionAttention: (alertLevel = 'amber') => postJson('/api/companion/test-attention', { alertLevel }),
    sliceBatch: (payload) => postJson('/api/workshop/batch-slice', payload),
    normalizePoses: (frames) => postJson('/api/workshop/normalize-poses', { frames }),
    cutoutCell: (payload) => postJson('/api/workshop/cutout', payload),
    previewSingleCat: (imageBase64) => postJson('/api/workshop/preview-cat', { imageBase64 }),
    importSingleCat: (payload) => postJson('/api/workshop/import-cat', payload),
    commitBatches: (payload) => postJson('/api/workshop/commit-batches', payload),
    getCatPoses: (packId, variantId) => (
      api(`/api/workshop/cat-poses?packId=${encodeURIComponent(packId)}&variantId=${encodeURIComponent(variantId)}`)
    ),
    renamePackOrCat: (payload) => postJson('/api/workshop/pack/rename', payload),
    moveCatToPack: (payload) => postJson('/api/workshop/pack/move', payload),
    deleteCatFromPack: (payload) => postJson('/api/workshop/pack/delete', payload),
    restoreDahei: () => postJson('/api/workshop/pack/restore-dahei'),
  };
}

export const workshopApi = createWorkshopApi();
