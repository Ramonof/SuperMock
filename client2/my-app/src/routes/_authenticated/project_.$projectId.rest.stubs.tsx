import ProjectName from "@/components/generic/ProjectName"
import RestStubList from "@/components/stub/rest/RestStubList"
import StubsInfo from "@/components/stub/rest/StubsInfo"
import { Container } from "@chakra-ui/react"
import { createFileRoute } from "@tanstack/react-router"
import { useState } from "react"
import type { RestStub } from "@/components/stub/rest/RestStubList"

export const Route = createFileRoute('/_authenticated/project_/$projectId/rest/stubs')({
  component: RestStubs,
})

function RestStubs() {
  const { projectId } = Route.useParams()
  const [restStubs, setRestStubs] = useState<RestStub[]>([])
  return (
    // <Stack h="100vh">
    // </Stack>
    <Container>
      <ProjectName ProjectId={projectId}/>
      <StubsInfo ProjectId={projectId}/>
      <RestStubList ProjectId={projectId} restStubs={restStubs} setRestStubs={setRestStubs}/>
    </Container>
  )
}
