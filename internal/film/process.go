package film

import "context"

func Process(ctx context.Context, in Input) (Report, error) {
	img, err := decode(in.Scan)
	if err != nil {
		return Report{}, err
	}
	if err = validate(in, img.Bounds()); err != nil {
		return Report{}, err
	}
	c, err := calibrate(in, img)
	if err != nil {
		return Report{}, err
	}
	return invert(ctx, img, in, c)
}
