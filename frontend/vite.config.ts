import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import tailwindcss from "@tailwindcss/vite";
import path from "node:path";

export default defineConfig({
  plugins: [vue(), tailwindcss()],
  resolve: {
    alias: {
      "@": path.resolve(__dirname, "./src"),
    },
  },
  server: {
    proxy: { "/api": process.env.VITE_API_PROXY || "http://127.0.0.1:8787" },
  },
  build: {
    sourcemap: true,
    cssMinify: true,
  },
});
