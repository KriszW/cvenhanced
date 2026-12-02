// Local ESLint rules of the web app (eslint.config.js wires them; rules.test.js tests them).
import path from 'node:path';

const FEATURES = 'features';

function relativeParts(file, srcDir) {
  const rel = path.relative(srcDir, file);
  if (rel.startsWith('..') || path.isAbsolute(rel)) return null;
  return rel.split(path.sep);
}

function resolveSpecifier(specifier, file, srcDir) {
  if (specifier.startsWith('@/')) return path.join(srcDir, specifier.slice(2));
  if (specifier.startsWith('./') || specifier.startsWith('../')) {
    return path.resolve(path.dirname(file), specifier);
  }
  return null;
}

function importSources(node) {
  return node.source && typeof node.source.value === 'string' ? node.source : null;
}

/** Features never import each other; src/shared imports neither features nor the app. */
const noCrossFeatureImports = {
  meta: {
    type: 'problem',
    docs: { description: 'Keep features apart: shared code lives in src/shared' },
    schema: [
      {
        type: 'object',
        properties: { srcDir: { type: 'string' } },
        required: ['srcDir'],
        additionalProperties: false,
      },
    ],
    messages: {
      otherFeature:
        'Feature "{{from}}" may not import feature "{{to}}": features never import each other; move shared code to src/shared.',
      featureToApp: 'Feature "{{from}}" may not import src/app: the app imports features, never the reverse.',
      sharedUp: 'src/shared may not import {{to}}: shared code knows no feature and no app wiring.',
    },
  },
  create(context) {
    const srcDir = path.resolve(context.options[0].srcDir);
    const file = context.filename;
    const fromParts = relativeParts(file, srcDir);
    if (!fromParts) return {};
    const fromArea = fromParts[0];
    const fromFeature = fromArea === FEATURES ? fromParts[1] : null;
    if (fromArea !== FEATURES && fromArea !== 'shared') return {};

    function check(sourceNode) {
      const target = resolveSpecifier(sourceNode.value, file, srcDir);
      if (!target) return;
      const toParts = relativeParts(target, srcDir);
      if (!toParts) return;
      const toArea = toParts[0];
      if (fromFeature) {
        if (toArea === FEATURES && toParts[1] && toParts[1] !== fromFeature) {
          context.report({ node: sourceNode, messageId: 'otherFeature', data: { from: fromFeature, to: toParts[1] } });
        } else if (toArea === 'app') {
          context.report({ node: sourceNode, messageId: 'featureToApp', data: { from: fromFeature } });
        }
        return;
      }
      if (toArea === FEATURES || toArea === 'app') {
        context.report({ node: sourceNode, messageId: 'sharedUp', data: { to: `src/${toArea}` } });
      }
    }

    return {
      ImportDeclaration(node) {
        check(node.source);
      },
      ExportNamedDeclaration(node) {
        const source = importSources(node);
        if (source) check(source);
      },
      ExportAllDeclaration(node) {
        check(node.source);
      },
      ImportExpression(node) {
        if (node.source.type === 'Literal' && typeof node.source.value === 'string') check(node.source);
      },
    };
  },
};

const HEX = /(^|[^\w&])#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})(?![\w-])/i;
const COLOUR_FUNCTION = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color-mix)\s*\(/i;

export function hasColourLiteral(text) {
  return HEX.test(text) || COLOUR_FUNCTION.test(text);
}

/** Colours come from src/theme.ts only. */
const noColourLiterals = {
  meta: {
    type: 'problem',
    docs: { description: 'No colour literals outside src/theme.ts' },
    schema: [],
    messages: {
      colour: 'Colour literal outside src/theme.ts: take the colour from the theme (theme colour name or CSS variable).',
    },
  },
  create(context) {
    return {
      Literal(node) {
        if (typeof node.value === 'string' && hasColourLiteral(node.value)) {
          context.report({ node, messageId: 'colour' });
        }
      },
      TemplateElement(node) {
        if (hasColourLiteral(node.value.raw)) context.report({ node, messageId: 'colour' });
      },
    };
  },
};

const QUERY_HOOKS = new Set([
  'useQuery',
  'useQueries',
  'useInfiniteQuery',
  'useSuspenseQuery',
  'useSuspenseQueries',
  'useSuspenseInfiniteQuery',
  'queryOptions',
  'infiniteQueryOptions',
]);
const MUTATION_HOOKS = new Set(['useMutation', 'mutationOptions']);
const READ_METHODS = new Set(['GET', 'HEAD']);
const WRITE_METHODS = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);

/** Reads live in queries.ts, writes in mutations.ts (the backend's CQRS split). */
const cqrsSplit = {
  meta: {
    type: 'problem',
    docs: { description: 'Queries and mutations live in separate files' },
    schema: [],
    messages: {
      queryHook: '{{name}} belongs in a queries.ts file.',
      mutationHook: '{{name}} belongs in a mutations.ts file.',
      read: 'api.{{name}} is a read: call it from a queries.ts file.',
      write: 'api.{{name}} changes data: call it from a mutations.ts file.',
    },
  },
  create(context) {
    const base = path.basename(context.filename);
    const isQueries = base === 'queries.ts';
    const isMutations = base === 'mutations.ts';
    return {
      ImportDeclaration(node) {
        if (node.source.value !== '@tanstack/react-query') return;
        for (const spec of node.specifiers) {
          if (spec.type !== 'ImportSpecifier') continue;
          const name = spec.imported.type === 'Identifier' ? spec.imported.name : spec.imported.value;
          if (QUERY_HOOKS.has(name) && !isQueries) {
            context.report({ node: spec, messageId: 'queryHook', data: { name } });
          } else if (MUTATION_HOOKS.has(name) && !isMutations) {
            context.report({ node: spec, messageId: 'mutationHook', data: { name } });
          }
        }
      },
      'CallExpression > MemberExpression.callee'(node) {
        if (node.object.type !== 'Identifier' || node.object.name !== 'api') return;
        if (node.property.type !== 'Identifier') return;
        const name = node.property.name;
        if (READ_METHODS.has(name) && !isQueries) {
          context.report({ node, messageId: 'read', data: { name } });
        } else if (WRITE_METHODS.has(name) && !isMutations) {
          context.report({ node, messageId: 'write', data: { name } });
        }
      },
    };
  },
};

export default {
  meta: { name: 'cve' },
  rules: {
    'no-cross-feature-imports': noCrossFeatureImports,
    'no-colour-literals': noColourLiterals,
    'cqrs-split': cqrsSplit,
  },
};
