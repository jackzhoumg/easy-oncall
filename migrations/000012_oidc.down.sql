drop table if exists oidc_login_states;
drop table if exists user_oidc_identities;
drop table if exists oidc_settings;
alter table users drop column if exists email;
