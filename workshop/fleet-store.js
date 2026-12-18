// 陈列馆猫包、全局陪伴设置、版本更新状态与本机智能体客户端联动状态存储

const stripVer = (ver) => String(ver || '').trim().replace(/^[vV]/, '');

export function createFleetStore() {
  let menuCloseHook = null;
  return {
    packs: [],
    settings: {},
    version: '2.1.1',
    update: null,
    checkingUpdate: false,
    syncSeq: 0,
    menuEl: null,
    agentsLoaded: false,
    agentsLoading: false,
    agentUniversalSnippet: '',
    testingAttention: false,

    nextSyncSeq() {
      return ++this.syncSeq;
    },
    applyServerState(data = {}) {
      this.packs = Array.isArray(data.packs) ? data.packs : [];
      this.settings = (data.settings && typeof data.settings === 'object') ? data.settings : {};
      const ver = stripVer(data.version) || stripVer(data.update?.currentVersion);
      if (ver) this.version = ver;
      if ('update' in data && !this.checkingUpdate) {
        this.update = (data.update && typeof data.update === 'object') ? data.update : null;
      }
    },
    setUpdate(upd) {
      this.update = (upd && typeof upd === 'object') ? upd : null;
      const curVer = stripVer(upd?.currentVersion);
      if (curVer) this.version = curVer;
    },
    openMenu(el, onClose = null) {
      this.closeMenu();
      this.menuEl = el || null;
      menuCloseHook = typeof onClose === 'function' ? onClose : null;
    },
    closeMenu() {
      if (this.menuEl) {
        this.menuEl.remove?.();
        this.menuEl = null;
      }
      if (menuCloseHook) {
        const hook = menuCloseHook;
        menuCloseHook = null;
        hook();
      }
    },
    reset() {
      this.closeMenu();
      Object.assign(this, {
        packs: [], settings: {}, version: '2.1.1', update: null, checkingUpdate: false, syncSeq: 0,
        agentsLoaded: false, agentsLoading: false, agentUniversalSnippet: '', testingAttention: false,
      });
    },
  };
}

export const fleetStore = createFleetStore();
