import { defaultLayout, parseLayout, withCollapsed, withSize, type LayoutState, type PanelId } from './layout';

const STORAGE_KEY = 'plumb.layout.v1';

function load(): LayoutState {
  try {
    return parseLayout(localStorage.getItem(STORAGE_KEY));
  } catch {
    return defaultLayout();
  }
}

/** Reactive, persisted layout shared by every panel. */
class Layout {
  state = $state<LayoutState>(load());

  collapsed(id: PanelId): boolean {
    return this.state.collapsed[id];
  }

  size(id: PanelId): number | null {
    return this.state.sizes[id];
  }

  toggle(id: PanelId) {
    this.commit(withCollapsed(this.state, id, !this.state.collapsed[id]));
  }

  setSize(id: PanelId, size: number | null) {
    this.commit(withSize(this.state, id, size));
  }

  reset() {
    this.commit(defaultLayout());
  }

  private commit(next: LayoutState) {
    this.state = next;
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    } catch {
      // Storage full or disabled: the layout still works for this session.
    }
  }
}

export const layout = new Layout();
