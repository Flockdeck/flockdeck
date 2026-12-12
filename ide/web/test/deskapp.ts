// The controller of a desktop window, with the desk the desktop window
// attaches as it first draws (app/Shell.tsx), for tests that use the desk or
// draw a part of the window without the whole of it. A phone's tests use
// Controller as it is, as the phone has no desk.
import { Controller } from "../src/app/controller.ts";
import { Desk } from "../src/desk/desk.ts";

export function deskController(...args: ConstructorParameters<typeof Controller>): Controller {
  const app = new Controller(...args);
  app.attachDesk((host) => new Desk(host));
  return app;
}
