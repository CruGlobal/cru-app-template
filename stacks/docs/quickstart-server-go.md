
The image holds one binary with three roles, and the Terraform runs each with
its own command:

- the web app: `/server`, the image's default, with its health check path set
  to `/up` (the module's default path is a Rails one);
- the job queue worker: `/server worker`, a second service with no load
  balancer, always running;
- the migrations: `/server migrate`, the module's `database_migrations`
  command (its default is the Rails one, so set it).

[docs/roles.md](./docs/roles.md) has the exact settings for each runtime.
