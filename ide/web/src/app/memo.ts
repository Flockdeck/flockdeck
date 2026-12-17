// A component drawn again only when its props change: by shallow equality,
// or as same says.
// preact/compat has one, but importing compat changes Preact's options for the
// whole app.
import { Component, h, type ComponentType } from "preact";
import { shallowEqual } from "./store.ts";

export function memo<P extends object>(c: ComponentType<P>, same: (a: P, b: P) => boolean = shallowEqual): ComponentType<P> {
  class Memo extends Component<P> {
    static displayName = `Memo(${c.displayName ?? c.name})`;
    override shouldComponentUpdate(next: P): boolean {
      return !same(this.props, next);
    }
    override render() {
      return h(c, this.props);
    }
  }
  return Memo as unknown as ComponentType<P>;
}
