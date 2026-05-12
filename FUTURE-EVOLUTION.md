# Project Goals

I want lit-ledger to be a platform similar to Plex, but self-hosted. The vision is that I want it to be extremely easy for my family to add trusted friends and contacts to our library and give them access to all media, as well as recommendations, progress tracking, digital downloads, browsing, searching, and ideally mobile apps with their profile (that can do all of the above) for both android and ios, featured in the mobile stores. Additionally, integration with platforms like readest or similar, as well as plugins for koreader and crosspoint.

In order to get the mobile apps on the stores, we need to present some value add that is not "everyone gets access to OUR library". That could either be some minimum thing like just user profiles with progress, or some open protocol, or the whole thing is open source with instructions on how to self host, and we self-host a version.

I want to self host everything on AWS, deployed automatically via CI/CD with zero downtime. In order to be cost-effective, I do not think we can do the docker-within-docker approach, and might need a smarter model for self-hosting calibre and ollama, especially on cheaper instances.

I want to be able to upload our entire digital library to whatever storage mechanism the platform is using.

I want users to be able to upload books. I want users to be able to create profiles with existing email accounts.

I need there to be book variants - that is, one book, but v1 is uploaded by user x, v2 is uploaded by user y, etc. Similar with physical books.

I basically want an extremely easy to use library management system that:

- Integrates with modern ereaders really well
- Is family/group focused
- Has specific admin accounts (and auth capabilities)
- Has phone apps
- Can be deployed on AWS (and is, via CI/CD), accessible through some specific endpoints, anywhere on the internet, behind auth
- Is secure
