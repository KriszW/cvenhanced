import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api, call, type Schemas } from '@/shared/api/client';
import { answersKey } from './queries';

function useInvalidateAnswers() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: answersKey });
}

/** POST /api/v1/autofill/answers: a new answer for the library. */
export function useCreateAnswer() {
  const invalidate = useInvalidateAnswers();
  return useMutation({
    mutationFn: (body: Schemas['SaveAnswer']) => call(api.POST('/api/v1/autofill/answers', { body })),
    onSuccess: invalidate,
  });
}

/** PUT /api/v1/autofill/answers/{id}: the owner's edit. */
export function useUpdateAnswer() {
  const invalidate = useInvalidateAnswers();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: Schemas['SaveAnswer'] }) =>
      call(api.PUT('/api/v1/autofill/answers/{id}', { params: { path: { id } }, body })),
    onSuccess: invalidate,
  });
}

/** DELETE /api/v1/autofill/answers/{id}: the answer leaves the library (kept, retired). */
export function useRetireAnswer() {
  const invalidate = useInvalidateAnswers();
  return useMutation({
    mutationFn: (id: string) => call(api.DELETE('/api/v1/autofill/answers/{id}', { params: { path: { id } } })),
    onSuccess: invalidate,
  });
}
