// @ts-check
import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  site: 'https://ravaniroshan.github.io',
  base: '/maintai',
  integrations: [
    starlight({
      title: 'Maintainer Agents',
      description: 'Open-source, local-first runtime for turning authorized bug reports into independently verified pull requests or offline patches.',
      social: [
        {
          icon: 'github',
          label: 'GitHub',
          href: 'https://github.com/RavaniRoshan/maintai',
        },
      ],
      customCss: ['./src/styles/custom.css'],
      sidebar: [
        {
          label: 'Tutorials',
          items: [
            { label: 'Quickstart: First Local Fix', slug: 'tutorials/first-local-fix' },
            { label: 'Local Ollama Inference in bwrap', slug: 'tutorials/local-ollama-worker' },
          ],
        },
        {
          label: 'How-To Guides',
          items: [
            { label: 'GitHub App & Guarded PRs', slug: 'guides/github-app-setup' },
            { label: 'Adaptive Model Routing', slug: 'guides/adaptive-model-routing' },
            { label: 'Containers, Offline Kit & Backups', slug: 'guides/containers-and-offline' },
          ],
        },
        {
          label: 'Explanation & Architecture',
          items: [
            { label: 'Modular Monolith Architecture', slug: 'explanation/architecture' },
            { label: 'Counterfactual Verification (V0–V4)', slug: 'explanation/counterfactual-verification' },
            { label: 'Security & Threat Model', slug: 'explanation/security-model' },
          ],
        },
        {
          label: 'Reference',
          items: [
            { label: 'CLI Commands & Exit Codes', slug: 'reference/cli' },
            { label: 'Manifests & JSON Contracts', slug: 'reference/manifests-and-schemas' },
            { label: 'Verified Runtime Matrix', slug: 'reference/verification-matrix' },
          ],
        },
      ],
    }),
  ],
});
