package rest

import (
	"fmt"

	"SuperStub/internal/domain/models"
)

func validateResponseSteps(stub models.RestStub) error {
	steps, err := models.ParseResponseSteps(stub.ResponseSequence)
	if err != nil {
		return err
	}
	for i, step := range steps {
		if err := validateRestStub(step.Apply(stub)); err != nil {
			return fmt.Errorf("response_sequence step %d: %w", i+1, err)
		}
	}
	return nil
}
