import { useState } from 'react'
import { createFileRoute, useLocation } from '@tanstack/react-router'
import ProjectForm from '@/components/project/ProjectForm'
import DatabaseConnections from '@/components/project/DatabaseConnections'
import SourceAccess from '@/components/project/SourceAccess'
import Teams from '@/components/project/Teams'
import Users from '@/components/project/Users'
import ProjectList from '@/components/project/ProjectList'

export const Route = createFileRoute('/_authenticated/projects')({ component: Projects })

function Projects() {
  const [directoryVersion, setDirectoryVersion] = useState(0)
  const sources = useLocation({ select: location => location.hash === 'data-sources' })
  return (
    <section className="page-wrap page-wrap--narrow">
      <div className="page-intro">
        <span className="eyebrow">Workspace</span>
        <h1 className="page-title">Your projects, <span className="gradient-text">in one place.</span></h1>
        <p className="page-lede">Create a mock project for each service or integration you want to build against.</p>
      </div>
      <ProjectForm onCreated={() => setDirectoryVersion(value => value + 1)} />
      <DatabaseConnections />
      <Users />
      <Teams />
      <SourceAccess initiallyOpen={sources} />
      <ProjectList key={directoryVersion} />
    </section>
  )
}
