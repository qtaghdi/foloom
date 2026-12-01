import { z } from 'zod';

const geometrySchema = z.object({ x: z.number().int(), y: z.number().int(), cx: z.number().int().positive(), cy: z.number().int().positive() });
export const objectSchema = z.object({ id: z.number().int().positive(), name: z.string(), kind: z.enum(['shape', 'picture']), geometry: geometrySchema, aspectLocked: z.boolean() });
export type Geometry = z.infer<typeof geometrySchema>;
export type SlideObject = z.infer<typeof objectSchema>;
