import type { NextConfig } from "next";

// The Go API. The browser only ever talks to this Next.js origin; /api is
// proxied, so the session cookie stays first-party and no CORS is needed.
const backend = process.env.BACKEND_URL ?? "http://127.0.0.1:8090";

const nextConfig: NextConfig = {
  // Every page is a signed-in client view fed by the Go API, so there is
  // nothing to prerender or cache on the server; Cache Components only adds
  // constraints here.
  cacheComponents: false,
  // Self-contained server bundle for the Docker image.
  output: "standalone",
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
  async rewrites() {
    return [{ source: "/api/:path*", destination: `${backend}/api/:path*` }];
  },
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
          { key: "X-Frame-Options", value: "DENY" },
          { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=()" },
        ],
      },
    ];
  },
};

export default nextConfig;
