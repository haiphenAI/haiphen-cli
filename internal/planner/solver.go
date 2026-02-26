package planner

import (
	"math"
)

// SolverConfig configures the Go-native dissipative BVP solver.
type SolverConfig struct {
	NumSteps         int
	NumPhases        int
	T                float64
	GoalStrength     float64
	WallStrength     float64
	BarrierSharpness float64
	MaxNewtonIter    int
	NewtonTol        float64
}

// DefaultSolverConfig returns sensible defaults matching the pipeline.
func DefaultSolverConfig() SolverConfig {
	return SolverConfig{
		NumSteps:         25,
		NumPhases:        5,
		T:                2.0,
		GoalStrength:     8.0,
		WallStrength:     50.0,
		BarrierSharpness: 10.0,
		MaxNewtonIter:    100,
		NewtonTol:        1e-8,
	}
}

// TrajectoryResult holds the output of the Go-native BVP solver.
type TrajectoryResult struct {
	TGrid           []float64   `json:"t_grid"`
	Q               [][]float64 `json:"q"`          // [coord_i][time_k]
	Velocities      [][]float64 `json:"velocities"` // [coord_i][time_k]
	ClassicalAction float64     `json:"classical_action"`
	EOMResidual     float64     `json:"eom_residual"`
	Converged       bool        `json:"converged"`
	Iterations      int         `json:"iterations"`
	MonoViolations  int         `json:"mono_violations"`
	Phases          []TrajPhase `json:"phases"`
}

// softplus computes a smooth approximation of max(0, x).
func softplus(x, sharpness float64) float64 {
	if sharpness*x > 30.0 {
		return x // avoid overflow
	}
	return math.Log(1.0+math.Exp(sharpness*x)) / sharpness
}

// potentialV computes the potential energy at configuration q.
// V = goalAttraction + dependencyBarriers + wallPenalties
func potentialV(q []float64, coords []CoordinateSpec, deps []DependencySpec, cfg SolverConfig) float64 {
	n := len(q)
	V := 0.0

	// Goal attraction: pull each coordinate toward its final value
	for i := 0; i < n && i < len(coords); i++ {
		diff := coords[i].Final - q[i]
		V += cfg.GoalStrength * diff * diff
	}

	// Dependency barriers: prerequisite must lead dependent
	coordIdx := make(map[string]int, len(coords))
	for i, c := range coords {
		coordIdx[c.Name] = i
	}
	for _, dep := range deps {
		fromIdx, okF := coordIdx[dep.From]
		toIdx, okT := coordIdx[dep.To]
		if !okF || !okT || fromIdx >= n || toIdx >= n {
			continue
		}
		// Penalize when dependent (To) is ahead of prerequisite (From)
		sp := softplus(q[toIdx]-q[fromIdx], cfg.BarrierSharpness)
		V += dep.Strength * sp * sp
	}

	// Wall penalties: keep coordinates in [0, 1]
	for i := 0; i < n; i++ {
		spLow := softplus(-q[i], cfg.BarrierSharpness)
		spHigh := softplus(q[i]-1.0, cfg.BarrierSharpness)
		V += cfg.WallStrength * (spLow*spLow + spHigh*spHigh)
	}

	return V
}

// gradV computes the numerical gradient of V via central differences.
func gradV(q []float64, coords []CoordinateSpec, deps []DependencySpec, cfg SolverConfig) []float64 {
	n := len(q)
	grad := make([]float64, n)
	eps := 1e-6
	qp := make([]float64, n)
	qm := make([]float64, n)

	for i := 0; i < n; i++ {
		copy(qp, q)
		copy(qm, q)
		qp[i] += eps
		qm[i] -= eps
		grad[i] = (potentialV(qp, coords, deps, cfg) - potentialV(qm, coords, deps, cfg)) / (2.0 * eps)
	}
	return grad
}

// buildInitialGuess creates a dependency-staggered sigmoid initial guess.
// Returns flat array of interior q values: x[k*n + i] = q_i at interior point k.
func buildInitialGuess(coords []CoordinateSpec, deps []DependencySpec, cfg SolverConfig) []float64 {
	n := len(coords)
	nInterior := cfg.NumSteps - 1
	x := make([]float64, nInterior*n)

	// Compute topological order for staggering
	offsets := make([]float64, n)
	coordIdx := make(map[string]int, n)
	for i, c := range coords {
		coordIdx[c.Name] = i
	}

	// Simple depth-first ordering from dependencies
	depth := make([]int, n)
	for _, dep := range deps {
		fi, okF := coordIdx[dep.From]
		ti, okT := coordIdx[dep.To]
		if okF && okT {
			if depth[fi]+1 > depth[ti] {
				depth[ti] = depth[fi] + 1
			}
		}
	}
	maxDepth := 0
	for _, d := range depth {
		if d > maxDepth {
			maxDepth = d
		}
	}

	// Stagger: earlier in dependency chain → earlier start
	for i := 0; i < n; i++ {
		if maxDepth > 0 {
			offsets[i] = float64(depth[i]) / float64(maxDepth+1) * 0.5
		}
	}

	dt := cfg.T / float64(cfg.NumSteps)
	for k := 0; k < nInterior; k++ {
		t := float64(k+1) * dt
		for i := 0; i < n; i++ {
			// Sigmoid from initial to final, offset by dependency depth
			tNorm := (t - offsets[i]*cfg.T) / (cfg.T * (1.0 - offsets[i]))
			tNorm = math.Max(0.0, math.Min(1.0, tNorm))
			qInit := coords[i].Initial
			qFinal := coords[i].Final
			x[k*n+i] = qInit + (qFinal-qInit)*tNorm
		}
	}
	return x
}

// eomResidual computes the discretized dissipative EOM residual.
// EOM: m_i * (q_{k+1} - 2*q_k + q_{k-1})/dt² + b_i * (q_{k+1} - q_{k-1})/(2*dt) + ∂V/∂q_i(q_k) = 0
// x contains interior points: x[k*n + i] for k=0..nInterior-1, i=0..n-1.
func eomResidual(x []float64, coords []CoordinateSpec, deps []DependencySpec, cfg SolverConfig) []float64 {
	n := len(coords)
	nInterior := cfg.NumSteps - 1
	dt := cfg.T / float64(cfg.NumSteps)
	dt2 := dt * dt

	F := make([]float64, nInterior*n)

	for k := 0; k < nInterior; k++ {
		// Build q_k (current configuration)
		qk := make([]float64, n)
		for i := 0; i < n; i++ {
			qk[i] = x[k*n+i]
		}

		// Build q_{k-1} and q_{k+1} (boundary-aware)
		qkm := make([]float64, n)
		qkp := make([]float64, n)
		for i := 0; i < n; i++ {
			if k == 0 {
				qkm[i] = coords[i].Initial
			} else {
				qkm[i] = x[(k-1)*n+i]
			}
			if k == nInterior-1 {
				qkp[i] = coords[i].Final
			} else {
				qkp[i] = x[(k+1)*n+i]
			}
		}

		// Gradient of V at q_k
		gV := gradV(qk, coords, deps, cfg)

		for i := 0; i < n; i++ {
			mass := coords[i].Mass
			damp := coords[i].Damping

			accel := (qkp[i] - 2.0*qk[i] + qkm[i]) / dt2
			vel := (qkp[i] - qkm[i]) / (2.0 * dt)

			F[k*n+i] = mass*accel + damp*vel + gV[i]
		}
	}
	return F
}

// eomJacobian computes the Jacobian of eomResidual via forward differences.
func eomJacobian(x []float64, coords []CoordinateSpec, deps []DependencySpec, cfg SolverConfig) [][]float64 {
	m := len(x)
	eps := 1e-7

	F0 := eomResidual(x, coords, deps, cfg)

	J := make([][]float64, m)
	for i := 0; i < m; i++ {
		J[i] = make([]float64, m)
	}

	xp := make([]float64, m)
	for j := 0; j < m; j++ {
		copy(xp, x)
		xp[j] += eps
		Fp := eomResidual(xp, coords, deps, cfg)
		for i := 0; i < m; i++ {
			J[i][j] = (Fp[i] - F0[i]) / eps
		}
	}
	return J
}

// solveLinearSystem solves Ax = b using Gaussian elimination with partial pivoting.
func solveLinearSystem(A [][]float64, b []float64) []float64 {
	n := len(b)
	if n == 0 {
		return nil
	}

	// Build augmented matrix
	aug := make([][]float64, n)
	for i := 0; i < n; i++ {
		aug[i] = make([]float64, n+1)
		copy(aug[i], A[i])
		aug[i][n] = b[i]
	}

	// Forward elimination with partial pivoting
	for col := 0; col < n; col++ {
		// Find pivot
		maxVal := math.Abs(aug[col][col])
		maxRow := col
		for row := col + 1; row < n; row++ {
			if v := math.Abs(aug[row][col]); v > maxVal {
				maxVal = v
				maxRow = row
			}
		}
		if maxVal < 1e-14 {
			continue // singular column, skip
		}
		// Swap
		aug[col], aug[maxRow] = aug[maxRow], aug[col]

		// Eliminate
		pivot := aug[col][col]
		for row := col + 1; row < n; row++ {
			factor := aug[row][col] / pivot
			for j := col; j <= n; j++ {
				aug[row][j] -= factor * aug[col][j]
			}
		}
	}

	// Back substitution
	x := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		x[i] = aug[i][n]
		for j := i + 1; j < n; j++ {
			x[i] -= aug[i][j] * x[j]
		}
		if math.Abs(aug[i][i]) > 1e-14 {
			x[i] /= aug[i][i]
		}
	}
	return x
}

// isotonic applies the Pool Adjacent Violators Algorithm for monotone non-decreasing projection.
// Returns projected values and count of violations corrected.
func isotonic(y []float64) ([]float64, int) {
	n := len(y)
	if n <= 1 {
		out := make([]float64, n)
		copy(out, y)
		return out, 0
	}

	// PAVA: pool adjacent violators
	out := make([]float64, n)
	copy(out, y)

	violations := 0
	for {
		changed := false
		for i := 0; i < n-1; i++ {
			if out[i] > out[i+1] {
				violations++
				// Find the pool: contiguous block violating monotonicity
				j := i + 1
				for j < n && out[j] < out[i] {
					j++
				}
				// Average the pool
				sum := 0.0
				for k := i; k < j; k++ {
					sum += out[k]
				}
				avg := sum / float64(j-i)
				for k := i; k < j; k++ {
					out[k] = avg
				}
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return out, violations
}

// computeClassicalAction computes S = ∫(T - V)dt via midpoint quadrature.
func computeClassicalAction(q [][]float64, coords []CoordinateSpec, deps []DependencySpec, cfg SolverConfig) float64 {
	nCoords := len(coords)
	nSteps := cfg.NumSteps
	dt := cfg.T / float64(nSteps)

	S := 0.0
	for k := 0; k < nSteps; k++ {
		// Midpoint configuration
		qMid := make([]float64, nCoords)
		for i := 0; i < nCoords; i++ {
			qMid[i] = 0.5 * (q[i][k] + q[i][k+1])
		}

		// Kinetic energy: T = Σ ½ m_i v_i²
		T := 0.0
		for i := 0; i < nCoords; i++ {
			v := (q[i][k+1] - q[i][k]) / dt
			T += 0.5 * coords[i].Mass * v * v
		}

		// Potential energy at midpoint
		V := potentialV(qMid, coords, deps, cfg)

		S += (T - V) * dt
	}
	return S
}

// extractPhases divides the trajectory into NumPhases segments and identifies
// active coordinates (those with delta > threshold) per phase.
func extractPhases(q [][]float64, coords []CoordinateSpec, deps []DependencySpec, cfg SolverConfig) []TrajPhase {
	nCoords := len(coords)
	nSteps := cfg.NumSteps
	nPhases := cfg.NumPhases
	if nPhases <= 0 {
		nPhases = 5
	}

	dt := cfg.T / float64(nSteps)
	stepsPerPhase := nSteps / nPhases
	if stepsPerPhase < 1 {
		stepsPerPhase = 1
	}

	var phases []TrajPhase

	for p := 0; p < nPhases; p++ {
		kStart := p * stepsPerPhase
		kEnd := (p + 1) * stepsPerPhase
		if p == nPhases-1 {
			kEnd = nSteps // last phase gets remainder
		}
		if kStart > nSteps {
			break
		}
		if kEnd > nSteps {
			kEnd = nSteps
		}

		tStart := float64(kStart) * dt
		tEnd := float64(kEnd) * dt

		phase := TrajPhase{
			Phase:  p + 1,
			Time:   []float64{tStart, tEnd},
			Forces: make(map[string]float64),
		}

		for i := 0; i < nCoords; i++ {
			start := q[i][kStart]
			end := q[i][kEnd]
			delta := end - start
			if math.Abs(delta) < 0.01 {
				continue // not active in this phase
			}

			phase.ActiveCoords = append(phase.ActiveCoords, struct {
				Name  string  `json:"name"`
				Start float64 `json:"start"`
				End   float64 `json:"end"`
				Delta float64 `json:"delta"`
			}{
				Name:  coords[i].Name,
				Start: round4(start),
				End:   round4(end),
				Delta: round4(delta),
			})

			// Approximate average force (mean |acceleration|)
			force := 0.0
			count := 0
			for k := kStart + 1; k < kEnd && k < nSteps; k++ {
				accel := (q[i][k+1] - 2.0*q[i][k] + q[i][k-1]) / (dt * dt)
				force += math.Abs(coords[i].Mass * accel)
				count++
			}
			if count > 0 {
				phase.Forces[coords[i].Name] = round4(force / float64(count))
			}
		}

		phases = append(phases, phase)
	}

	return phases
}

// SolveTrajectory is the main entry point for the Go-native dissipative BVP solver.
// It solves the discretized EOM: m q̈ + b q̇ = -∂V/∂q using Newton's method.
func SolveTrajectory(coords []CoordinateSpec, deps []DependencySpec, couplings []CouplingSpec, cfg SolverConfig) *TrajectoryResult {
	n := len(coords)
	if n == 0 {
		return &TrajectoryResult{Converged: false}
	}

	// Apply defaults
	if cfg.MaxNewtonIter <= 0 {
		cfg.MaxNewtonIter = 100
	}
	if cfg.NewtonTol <= 0 {
		cfg.NewtonTol = 1e-8
	}
	if cfg.NumSteps <= 0 {
		cfg.NumSteps = 25
	}
	if cfg.T <= 0 {
		cfg.T = 2.0
	}

	nInterior := cfg.NumSteps - 1
	dt := cfg.T / float64(cfg.NumSteps)

	// Build initial guess
	x := buildInitialGuess(coords, deps, cfg)

	// Newton iteration
	converged := false
	iterations := 0
	for iter := 0; iter < cfg.MaxNewtonIter; iter++ {
		iterations = iter + 1
		F := eomResidual(x, coords, deps, cfg)

		// Check convergence: RMS of residual
		rms := 0.0
		for _, f := range F {
			rms += f * f
		}
		rms = math.Sqrt(rms / float64(len(F)))
		if rms < cfg.NewtonTol {
			converged = true
			break
		}

		// Compute Jacobian and solve Newton step
		J := eomJacobian(x, coords, deps, cfg)
		negF := make([]float64, len(F))
		for i, f := range F {
			negF[i] = -f
		}
		delta := solveLinearSystem(J, negF)

		// Line search: backtracking to ensure decrease
		alpha := 1.0
		for ls := 0; ls < 10; ls++ {
			xNew := make([]float64, len(x))
			for i := range x {
				xNew[i] = x[i] + alpha*delta[i]
			}
			FNew := eomResidual(xNew, coords, deps, cfg)
			rmsNew := 0.0
			for _, f := range FNew {
				rmsNew += f * f
			}
			rmsNew = math.Sqrt(rmsNew / float64(len(FNew)))
			if rmsNew < rms {
				copy(x, xNew)
				break
			}
			alpha *= 0.5
			if ls == 9 {
				// Accept step anyway
				for i := range x {
					x[i] += alpha * delta[i]
				}
			}
		}
	}

	// Reconstruct full trajectories including boundaries
	q := make([][]float64, n)
	for i := 0; i < n; i++ {
		q[i] = make([]float64, cfg.NumSteps+1)
		q[i][0] = coords[i].Initial
		for k := 0; k < nInterior; k++ {
			q[i][k+1] = x[k*n+i]
		}
		q[i][cfg.NumSteps] = coords[i].Final
	}

	// Isotonic projection for monotonicity (interior points only, preserve boundaries)
	totalViolations := 0
	for i := 0; i < n; i++ {
		projected, violations := isotonic(q[i])
		totalViolations += violations
		q[i] = projected
		// Re-pin boundary values after projection
		q[i][0] = coords[i].Initial
		q[i][cfg.NumSteps] = coords[i].Final
	}

	// Compute velocities via central differences
	velocities := make([][]float64, n)
	for i := 0; i < n; i++ {
		velocities[i] = make([]float64, cfg.NumSteps+1)
		velocities[i][0] = (q[i][1] - q[i][0]) / dt
		for k := 1; k < cfg.NumSteps; k++ {
			velocities[i][k] = (q[i][k+1] - q[i][k-1]) / (2.0 * dt)
		}
		velocities[i][cfg.NumSteps] = (q[i][cfg.NumSteps] - q[i][cfg.NumSteps-1]) / dt
	}

	// Compute classical action S = ∫(T-V)dt
	action := computeClassicalAction(q, coords, deps, cfg)

	// Compute EOM residual for reporting
	// Rebuild x from projected q for residual computation
	xFinal := make([]float64, nInterior*n)
	for k := 0; k < nInterior; k++ {
		for i := 0; i < n; i++ {
			xFinal[k*n+i] = q[i][k+1]
		}
	}
	Ffinal := eomResidual(xFinal, coords, deps, cfg)
	eomRMS := 0.0
	for _, f := range Ffinal {
		eomRMS += f * f
	}
	if len(Ffinal) > 0 {
		eomRMS = math.Sqrt(eomRMS / float64(len(Ffinal)))
	}

	// Time grid
	tGrid := make([]float64, cfg.NumSteps+1)
	for k := 0; k <= cfg.NumSteps; k++ {
		tGrid[k] = float64(k) * dt
	}

	// Extract phases
	phases := extractPhases(q, coords, deps, cfg)

	return &TrajectoryResult{
		TGrid:           tGrid,
		Q:               q,
		Velocities:      velocities,
		ClassicalAction: round4(action),
		EOMResidual:     round4(eomRMS),
		Converged:       converged,
		Iterations:      iterations,
		MonoViolations:  totalViolations,
		Phases:          phases,
	}
}
