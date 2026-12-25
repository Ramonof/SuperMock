import { createFileRoute, Outlet, redirect } from '@tanstack/react-router'

export const Route = createFileRoute('/about')({
  beforeLoad: ({location}) => {
    if (location.pathname.replace(/\/$/, '') === '/about') throw redirect({to: '/about/overview', replace:true})
  },
  component: Outlet,
})
