import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  createWeightProfile,
  DEFAULT_WEIGHTS,
  deleteWeightProfile,
  listWeightProfiles,
  normalizeWeights,
  updateWeightProfile,
  type Weights,
} from '@/entities/weight-profile'

const queryKey = ['weight-profiles']

export function useWeightProfiles() {
  const queryClient = useQueryClient()
  const [weights, setWeights] = useState<Weights>({ ...DEFAULT_WEIGHTS })
  const [selectedProfileId, setSelectedProfileId] = useState<number | null>(null)
  const profilesQuery = useQuery({
    queryKey,
    queryFn: ({ signal }) => listWeightProfiles(signal),
  })
  const profiles = profilesQuery.data ?? []

  function selectProfile(id: number | null) {
    setSelectedProfileId(id)
    const profile = profiles.find((item) => item.id === id)
    setWeights(profile ? normalizeWeights(profile.weights) : { ...DEFAULT_WEIGHTS })
  }

  function changeWeights(next: Weights) {
    setWeights(next)
    setSelectedProfileId(null)
  }

  const saveProfile = useMutation({
    mutationFn: (input: { name: string; weights: Weights }) =>
      selectedProfileId == null
        ? createWeightProfile(input)
        : updateWeightProfile(selectedProfileId, input),
    onSuccess: (profile) => {
      setSelectedProfileId(profile.id)
      setWeights(normalizeWeights(profile.weights))
      void queryClient.invalidateQueries({ queryKey })
    },
  })
  const removeProfile = useMutation({
    mutationFn: deleteWeightProfile,
    onSuccess: () => {
      selectProfile(null)
      void queryClient.invalidateQueries({ queryKey })
    },
  })

  return {
    weights,
    editorProps: {
      weights,
      profiles,
      selectedProfileId,
      onSelectProfile: selectProfile,
      onChange: changeWeights,
      onSaveProfile: (name: string, weights: Weights) => saveProfile.mutate({ name, weights }),
      onDeleteProfile: (id: number) => removeProfile.mutate(id),
    },
    saveError: saveProfile.error,
    removeError: removeProfile.error,
  }
}
