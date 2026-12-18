import { parseFacetPaths, withFacetPath, withoutFacetPath } from './facets';

const STORAGE_KEY = 'plumb.facets.v1';

function load(): string[] {
  try {
    return parseFacetPaths(localStorage.getItem(STORAGE_KEY));
  } catch {
    return [];
  }
}

/** Raw field paths the user added as facets, remembered per browser like the layout. */
class FacetPaths {
  paths = $state<string[]>(load());

  add(path: string) {
    this.commit(withFacetPath(this.paths, path));
  }

  remove(path: string) {
    this.commit(withoutFacetPath(this.paths, path));
  }

  private commit(next: string[]) {
    this.paths = next;
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    } catch {
      // Storage full or disabled: the facets still work for this session.
    }
  }
}

export const facetPaths = new FacetPaths();
