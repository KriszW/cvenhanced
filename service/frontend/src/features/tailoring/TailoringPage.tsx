import type { JSX } from 'react';
import { useSearchParams } from 'react-router';
import { TailoringDetail } from './TailoringDetail';
import { TailoringList } from './TailoringList';

/**
 * The tailoring feature is one route (/tailoring); ?id=<id> is one tailoring, anything else the
 * list of every tailoring.
 */
export default function TailoringPage(): JSX.Element {
  const [params] = useSearchParams();
  const id = params.get('id');
  if (id) return <TailoringDetail key={id} id={id} />;
  return <TailoringList />;
}
