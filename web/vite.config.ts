import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
	plugins: [
		sveltekit({
			adapter: adapter(),
			// One script for the whole site. Otherwise opening a page can need another download, which
			// fails without a connection or after a deploy.
			output: { bundleStrategy: 'single' }
		})
	],
	// The Go server, for `npm run dev`.
	server: { proxy: { '/api': 'http://localhost:8080' } },
	test: { include: ['src/**/*.test.ts'] }
});
