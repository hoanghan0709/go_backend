import { DurableObject } from "cloudflare:workers";

const port = 8080;
const inactivityTimeoutMs = 5 * 60 * 1000;
const startupTimeoutMs = 45_000;

export class GoBackend extends DurableObject {
  ready = false;
  starting;

  async fetch(request) {
    const container = this.ctx.container;
    if (!container || !this.env.DATABASE_URL?.trim() || !this.env.JWT_SECRET?.trim()) {
      console.error("Missing Go container binding or required backend secrets");
      return new Response("Backend unavailable", { status: 503 });
    }

    if (!this.ready || !container.running) {
      this.starting ??= this.start(container).finally(() => {
        this.starting = undefined;
      });
      try {
        await this.starting;
      } catch {
        console.error("Go backend failed to become ready");
        return new Response("Backend unavailable", { status: 503 });
      }
    }

    const url = new URL(request.url);
    url.protocol = "http:";
    url.host = "container";
    url.port = "";
    const forwarded = new Request(url, new Request(request, { redirect: "manual" }));
    forwarded.headers.delete("host");

    try {
      return await container.getTcpPort(port).fetch(forwarded);
    } catch {
      this.ready = false;
      console.error("Go backend connection failed");
      return new Response("Backend unavailable", { status: 502 });
    }
  }

  async start(container) {
    this.ready = false;
    if (!container.running) {
      container.start({
        image: container.images.base,
        instance: "lite",
        enableInternet: true,
        env: {
          DATABASE_URL: this.env.DATABASE_URL,
          JWT_SECRET: this.env.JWT_SECRET,
        },
      });
    }
    await container.setInactivityTimeout(inactivityTimeoutMs);

    const backend = container.getTcpPort(port);
    const deadline = Date.now() + startupTimeoutMs;
    while (container.running && Date.now() < deadline) {
      try {
        const response = await backend.fetch("http://container/health", {
          signal: AbortSignal.timeout(1000),
        });
        await response.body?.cancel();
        if (response.ok) {
          this.ready = true;
          return;
        }
      } catch {
        // The port may still be closed while Go connects to PostgreSQL.
      }
      await scheduler.wait(250);
    }
    throw new Error("Go backend did not pass its health check");
  }
}

export default {
  fetch(request, env) {
    return env.GO_BACKEND.getByName("api").fetch(request);
  },
};
